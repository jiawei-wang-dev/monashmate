package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/readiness"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	mysqlplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/redis/go-redis/v9"
)

func main() {
	os.Exit(run())
}

func run() int {
	configPath := flag.String("config", configPathFromEnvironment(), "path to a JSON configuration file")
	flag.Parse()
	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load configuration", "error", err)
		return 1
	}
	if !cfg.CampusPublishing.OutboxRelayEnabled && !cfg.CampusPublishing.IndexWorkerEnabled {
		slog.Error("campus publishing has no enabled component")
		return 1
	}
	logger := observability.NewLogger(cfg.Log.Level, cfg.Telemetry.ServiceName)
	slog.SetDefault(logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	telemetry, err := observability.SetupTelemetry(ctx, cfg.Telemetry, logger)
	if err != nil {
		logger.Error("failed to initialize OpenTelemetry", "error", err)
		return 1
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Telemetry.ExportTimeout.Value())
		defer cancel()
		if err := telemetry.Shutdown(shutdownCtx); err != nil {
			logger.Error("failed to shut down OpenTelemetry", "error", err)
		}
	}()
	if cfg.RuntimeMetrics.Enabled {
		metrics.SetDefault(metrics.New())
		defer metrics.SetDefault(nil)
	}
	if err := runWorker(ctx, cfg, logger); err != nil {
		logger.Error("campus index worker stopped with an error", "error", err)
		return 1
	}
	return 0
}

func runWorker(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	mysqlClient, err := mysqlplatform.New(mysqlplatform.Config{
		DSN: cfg.MySQL.DSN, MaxOpenConns: cfg.MySQL.MaxOpenConns,
		MaxIdleConns: cfg.MySQL.MaxIdleConns, ConnMaxLifetime: cfg.MySQL.ConnMaxLifetime.Value(),
		ConnMaxIdleTime: cfg.MySQL.ConnMaxIdleTime.Value(),
		RequestTimeout:  cfg.MySQL.RequestTimeout.Value(),
	})
	if err != nil {
		return err
	}
	defer mysqlClient.Close()
	startupCtx, cancel := context.WithTimeout(ctx, cfg.MySQL.RequestTimeout.Value())
	defer cancel()
	if err := mysqlClient.Ping(startupCtx); err != nil {
		return fmt.Errorf("MySQL is not ready: %w", err)
	}
	if err := mysqlClient.VerifySchema(startupCtx); err != nil {
		return fmt.Errorf("verify MySQL schema; run campus-storage-release -apply-migrations first: %w", err)
	}
	redisClient := redis.NewClient(&redis.Options{
		Addr: cfg.Redis.Address, Username: cfg.Redis.Username, Password: cfg.Redis.Password, DB: cfg.Redis.DB,
		DialTimeout: cfg.Redis.DialTimeout.Value(), ReadTimeout: cfg.Redis.ReadTimeout.Value(),
		WriteTimeout: cfg.Redis.WriteTimeout.Value(),
	})
	defer redisClient.Close()
	if err := redisClient.Ping(startupCtx).Err(); err != nil {
		return fmt.Errorf("Redis is not ready: %w", err)
	}

	publishingConfig := publishing.Config{
		StreamKey: cfg.CampusPublishing.StreamKey, DeadLetterKey: cfg.CampusPublishing.DeadLetterKey,
		ConsumerGroup: cfg.CampusPublishing.ConsumerGroup, ConsumerName: runtimeConsumerName(cfg.CampusPublishing.ConsumerName),
		RelayBatchSize: cfg.CampusPublishing.RelayBatchSize, WorkerBatchSize: cfg.CampusPublishing.WorkerBatchSize,
		BulkSize: cfg.CampusPublishing.BulkSize, MaxAttempts: cfg.CampusPublishing.MaxAttempts,
		RelayPoll: cfg.CampusPublishing.RelayPollInterval.Value(), WorkerBlock: cfg.CampusPublishing.WorkerBlockTimeout.Value(),
		ClaimIdle: cfg.CampusPublishing.ClaimIdleTimeout.Value(), BaseBackoff: cfg.CampusPublishing.RetryBaseBackoff.Value(),
		MaxBackoff: cfg.CampusPublishing.RetryMaxBackoff.Value(), ShutdownTimeout: cfg.CampusPublishing.ShutdownTimeout.Value(),
	}
	store, err := publishing.NewMySQLStore(mysqlClient.DB())
	if err != nil {
		return err
	}
	stream, err := publishing.NewRedisStream(redisClient, publishingConfig)
	if err != nil {
		return err
	}
	var relay *publishing.Relay
	if cfg.CampusPublishing.OutboxRelayEnabled {
		relay, err = publishing.NewRelay(store, stream, publishingConfig, logger)
		if err != nil {
			return err
		}
	}
	var worker *publishing.Worker
	if cfg.CampusPublishing.IndexWorkerEnabled {
		esClient, err := elasticsearchplatform.New(elasticsearchplatform.Config{
			Addresses: cfg.Elasticsearch.Addresses, Username: cfg.Elasticsearch.Username,
			Password: cfg.Elasticsearch.Password, RequestTimeout: cfg.Elasticsearch.RequestTimeout.Value(),
		})
		if err != nil {
			return err
		}
		defer esClient.Close(context.Background())
		indexStore, err := publishing.NewElasticsearchStoreWithVector(esClient, cfg.CampusPublishing.IndexName, cfg.Embedding.Dimension)
		if err != nil {
			return err
		}
		if err := indexStore.VerifyMapping(startupCtx); err != nil {
			return err
		}
		if err := readiness.CheckIndexKeys(startupCtx, esClient, cfg.CampusPublishing.IndexName); err != nil {
			return fmt.Errorf("validate Campus index before worker startup: %w", err)
		}

		factStore, err := fact.NewMySQLStore(mysqlClient.DB())
		if err != nil {
			return err
		}
		factService, err := fact.NewService(factStore)
		if err != nil {
			return err
		}
		embeddingAPIKey := strings.TrimSpace(os.Getenv(cfg.Embedding.APIKeyEnv))
		if embeddingAPIKey == "" {
			return fmt.Errorf("campus index worker requires embedding API key in %s", cfg.Embedding.APIKeyEnv)
		}
		embeddingProvider, err := embedding.NewOpenAICompatible(embedding.OpenAICompatibleConfig{
			BaseURL: cfg.Embedding.BaseURL, APIKey: embeddingAPIKey, Model: cfg.Embedding.Model,
			Dimension: cfg.Embedding.Dimension, Timeout: cfg.Embedding.RequestTimeout.Value(),
		})
		if err != nil {
			return fmt.Errorf("initialize campus embedding provider: %w", err)
		}
		processor, err := publishing.NewProcessorWithEmbedding(store, indexStore, factService, embeddingProvider,
			publishing.EmbeddingOptions{Model: cfg.Embedding.Model, Dimension: cfg.Embedding.Dimension,
				BatchSize: cfg.CampusPublishing.EmbeddingBatchSize}, publishingConfig.BulkSize)
		if err != nil {
			return err
		}
		worker, err = publishing.NewWorker(stream, store, processor, publishingConfig, logger)
		if err != nil {
			return err
		}
	}

	workerCtx, workerCancel := context.WithCancel(ctx)
	defer workerCancel()
	errorsChannel := make(chan error, 2)
	components := 0
	if cfg.CampusPublishing.OutboxRelayEnabled {
		components++
		go func() { errorsChannel <- relay.Run(workerCtx) }()
	}
	if cfg.CampusPublishing.IndexWorkerEnabled {
		components++
		go func() { errorsChannel <- worker.Run(workerCtx) }()
	}
	select {
	case <-ctx.Done():
		workerCancel()
	case err := <-errorsChannel:
		workerCancel()
		if err != nil {
			return err
		}
		components--
	}
	shutdownTimer := time.NewTimer(cfg.CampusPublishing.ShutdownTimeout.Value())
	defer shutdownTimer.Stop()
	for components > 0 {
		select {
		case err := <-errorsChannel:
			components--
			if err != nil && !errors.Is(err, context.Canceled) {
				return err
			}
		case <-shutdownTimer.C:
			return errors.New("campus index worker graceful shutdown timed out")
		}
	}
	return nil
}

func runtimeConsumerName(base string) string {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "localhost"
	}
	return fmt.Sprintf("%s-%s-%d", base, hostname, os.Getpid())
}

func configPathFromEnvironment() string {
	if value := os.Getenv("WATCHOPS_CONFIG_FILE"); value != "" {
		return value
	}
	return "configs/config.json"
}
