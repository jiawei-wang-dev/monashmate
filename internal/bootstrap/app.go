package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	agenteino "github.com/jiawei-wang-dev/WatchOps-Lite/internal/agent/eino"
	applicationchat "github.com/jiawei-wang-dev/WatchOps-Lite/internal/application/chat"
	campusadmin "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/admin"
	campusauth "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/conversation"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/chunker"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	campusgraph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/ingestion"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	campusmemory "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/portal"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/readiness"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/eval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/feedback"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/mcp"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/memory/longterm"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/memory/session/redisstore"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/multiagent"
	runtimemetrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	mysqlplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/profile"
	retrievalknowledge "github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/knowledge"
	retrievallogs "github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/logs"
	retrievalmetrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/metrics"
	retrievaltraces "github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/traces"
	httptransport "github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/handler"
	"github.com/redis/go-redis/v9"
)

type App struct {
	learningAutomation  *portal.Service
	server              *http.Server
	logger              *slog.Logger
	redisClient         *redis.Client
	elasticsearchClient *elasticsearchplatform.Client
	mysqlClient         *mysqlplatform.Client
	shutdownTimeout     time.Duration
}

// New is intentionally the only broad composition root: infrastructure clients,
// stores, tools, agents, and transports are wired here so feature packages can
// stay focused on domain behavior instead of hidden global dependencies.
func New(cfg config.Config, logger *slog.Logger) (*App, error) {
	var campusTokens *campusauth.TokenManager
	if cfg.Auth.Enabled {
		if !cfg.MySQL.Enabled {
			return nil, errors.New("campus auth requires MySQL")
		}
		var err error
		campusTokens, err = campusauth.NewTokenManager(cfg.Auth.HMACSecret, cfg.Auth.TokenTTL.Value())
		if err != nil {
			return nil, err
		}
	}
	var metricsHandler http.Handler
	runtimemetrics.SetDefault(nil)
	if cfg.RuntimeMetrics.Enabled {
		collector := runtimemetrics.New()
		runtimemetrics.SetDefault(collector)
		metricsHandler = collector.Handler()
	}
	embeddingProvider := buildEmbeddingProvider(cfg, logger)
	reranker := buildReranker(cfg, logger)
	var elasticsearchClient *elasticsearchplatform.Client
	knowledgeStore := retrievalknowledge.Store(retrievalknowledge.UnavailableStore{})
	if cfg.Elasticsearch.Enabled {
		client, err := elasticsearchplatform.New(elasticsearchplatform.Config{
			Addresses:      cfg.Elasticsearch.Addresses,
			Username:       cfg.Elasticsearch.Username,
			Password:       cfg.Elasticsearch.Password,
			RequestTimeout: cfg.Elasticsearch.RequestTimeout.Value(),
		})
		if err != nil {
			return nil, err
		}
		elasticsearchClient = client
		vectorDimension := 0
		if embeddingProvider != nil {
			vectorDimension = embeddingProvider.Dimension()
		}
		store, err := retrievalknowledge.NewElasticsearchStoreWithVector(
			client,
			cfg.Elasticsearch.KnowledgeIndex,
			vectorDimension,
		)
		if err != nil {
			_ = client.Close(context.Background())
			return nil, err
		}
		knowledgeStore = store
	}
	knowledgeService, err := retrievalknowledge.NewServiceWithReranker(
		knowledgeStore,
		embeddingProvider,
		reranker,
		retrievalknowledge.ServiceConfig{
			ChunkMaxSize:     cfg.Knowledge.ChunkMaxSize,
			RetrievalMode:    cfg.Knowledge.RetrievalMode,
			BM25TopK:         cfg.Knowledge.BM25TopK,
			VectorTopK:       cfg.Knowledge.VectorTopK,
			FinalTopK:        cfg.Knowledge.FinalTopK,
			RRFK:             cfg.Knowledge.RRFK,
			FallbackToBM25:   cfg.Knowledge.FallbackToBM25,
			RerankCandidateK: cfg.Rerank.CandidateK,
			RerankTopK:       cfg.Rerank.TopK,
		},
	)
	if err != nil {
		if elasticsearchClient != nil {
			_ = elasticsearchClient.Close(context.Background())
		}
		return nil, err
	}
	if cfg.Elasticsearch.Enabled {
		indexContext, cancel := context.WithTimeout(context.Background(), cfg.Elasticsearch.RequestTimeout.Value())
		if err := knowledgeService.EnsureIndex(indexContext); err != nil {
			logger.Warn("Elasticsearch knowledge index is not ready; startup will continue", "error", err)
		}
		cancel()
	}

	var logsSearcher *retrievallogs.Service
	if strings.EqualFold(cfg.Logs.Backend, "elasticsearch") && elasticsearchClient != nil {
		logsStore, err := retrievallogs.NewElasticsearchStore(
			elasticsearchClient,
			cfg.Logs.Index,
		)
		if err != nil {
			_ = elasticsearchClient.Close(context.Background())
			return nil, err
		}
		logsSearcher, err = retrievallogs.NewService(logsStore)
		if err != nil {
			_ = elasticsearchClient.Close(context.Background())
			return nil, err
		}
		indexContext, cancel := context.WithTimeout(
			context.Background(),
			cfg.Elasticsearch.RequestTimeout.Value(),
		)
		if err := logsSearcher.EnsureIndex(indexContext); err != nil {
			logger.Warn("Elasticsearch logs index is not ready; startup will continue", "error", err)
		}
		cancel()
	}

	var metricsStore retrievalmetrics.Store
	var metricsSearcher *retrievalmetrics.Service
	metricsProvider := "http"
	if strings.EqualFold(cfg.Metrics.Backend, "prometheus") {
		store, err := retrievalmetrics.NewPrometheusClient(
			cfg.Metrics.BaseURL,
			cfg.Metrics.RequestTimeout.Value(),
		)
		if err != nil {
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		metricsStore = store
		metricsSearchStore := metricsStore
		if cfg.MCP.Enabled {
			client, err := mcp.NewHTTPClient(cfg.MCP.ServerURL, cfg.MCP.Timeout.Value())
			if err != nil {
				logger.Warn("MCP metrics client is not ready; Prometheus HTTP metrics path will be used", "error", err)
			} else {
				metricsProvider = "mcp"
				metricsSearchStore = retrievalmetrics.NewMCPStore(client)
			}
		}
		metricsSearcher, err = retrievalmetrics.NewService(metricsSearchStore, cfg.Metrics.Queries)
		if err != nil {
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
	}

	var tracesSearcher *retrievaltraces.Service
	if strings.EqualFold(cfg.Traces.Backend, "jaeger") {
		tracesStore, err := retrievaltraces.NewJaegerClient(
			cfg.Traces.BaseURL,
			cfg.Traces.RequestTimeout.Value(),
		)
		if err != nil {
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		tracesSearcher, err = retrievaltraces.NewService(tracesStore)
		if err != nil {
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
	}

	toolConfig := agenteino.MockToolsConfig{
		LogsBackend:           cfg.Logs.Backend,
		LogsIndex:             cfg.Logs.Index,
		LogsDefaultLimit:      cfg.Logs.DefaultLimit,
		LogsFallbackToMock:    cfg.Logs.FallbackToMock,
		LogsSearcher:          logsSearcher,
		MetricsBackend:        cfg.Metrics.Backend,
		MetricsBaseURL:        cfg.Metrics.BaseURL,
		MetricsProvider:       metricsProvider,
		MetricsFallbackToMock: cfg.Metrics.FallbackToMock,
		MetricsTimeout:        cfg.Metrics.RequestTimeout.Value(),
		MetricsSearcher:       metricsSearcher,
		AlertsBackend:         cfg.Metrics.Backend,
		AlertsBaseURL:         cfg.Metrics.BaseURL,
		AlertsFallbackToMock:  cfg.Metrics.FallbackToMock,
		AlertsTimeout:         cfg.Metrics.RequestTimeout.Value(),
		AlertsStore:           metricsStore,
		TracesBackend:         cfg.Traces.Backend,
		TracesBaseURL:         cfg.Traces.BaseURL,
		TracesDefaultService:  cfg.Traces.DefaultService,
		TracesDefaultLimit:    cfg.Traces.DefaultLimit,
		TracesFallbackToMock:  cfg.Traces.FallbackToMock,
		TracesTimeout:         cfg.Traces.RequestTimeout.Value(),
		TracesSearcher:        tracesSearcher,
	}
	if strings.EqualFold(cfg.Logs.Backend, "elasticsearch") {
		toolConfig.LogsTimeout = cfg.Elasticsearch.RequestTimeout.Value()
	}
	if cfg.Elasticsearch.Enabled {
		toolConfig.KnowledgeSearcher = knowledgeService
		toolConfig.KnowledgeTimeout = cfg.Elasticsearch.RequestTimeout.Value()
	}
	tools, err := agenteino.BuildMockToolsWithConfig(toolConfig)
	if err != nil {
		if elasticsearchClient != nil {
			_ = elasticsearchClient.Close(context.Background())
		}
		return nil, err
	}

	// Redis backs short-lived conversation context only. If this layer is
	// unavailable we fail fast, because bounded recent messages and rolling
	// summaries are part of the Chat prompt contract.
	redisClient := redis.NewClient(&redis.Options{
		Addr:         cfg.Redis.Address,
		Username:     cfg.Redis.Username,
		Password:     cfg.Redis.Password,
		DB:           cfg.Redis.DB,
		DialTimeout:  cfg.Redis.DialTimeout.Value(),
		ReadTimeout:  cfg.Redis.ReadTimeout.Value(),
		WriteTimeout: cfg.Redis.WriteTimeout.Value(),
	})
	sessionStore, err := redisstore.New(
		redisClient,
		cfg.Session.RecentWindowSize,
		cfg.Session.TTL.Value(),
	)
	if err != nil {
		_ = redisClient.Close()
		if elasticsearchClient != nil {
			_ = elasticsearchClient.Close(context.Background())
		}
		return nil, err
	}
	campusConversations, err := conversation.New(redisClient, cfg.Session.TTL.Value())
	if err != nil {
		_ = redisClient.Close()
		return nil, err
	}

	var mysqlClient *mysqlplatform.Client
	feedbackStore := feedback.Store(feedback.UnavailableStore{})
	evalStore := eval.Store(eval.UnavailableStore{})
	var longTermMemoryService *longterm.Service
	var profileLoader profile.Loader
	var campusAuthService *campusauth.Service
	var campusFactService *fact.Service
	var campusDocumentService *campusadmin.Service
	var campusLearningService *learning.Service
	var campusReviewService *learning.ReviewService
	var campusHITLService *learning.HITLService
	var campusChatRuntime *campusgraph.Runtime
	var campusMemoryService *campusmemory.Service
	var campusPortalService *portal.Service
	// MySQL is optional for the demo path: unavailable stores preserve public API
	// behavior while surfacing degraded feedback/eval/memory capability.
	if cfg.MySQL.Enabled {
		client, err := mysqlplatform.New(mysqlplatform.Config{
			DSN:             cfg.MySQL.DSN,
			MaxOpenConns:    cfg.MySQL.MaxOpenConns,
			MaxIdleConns:    cfg.MySQL.MaxIdleConns,
			ConnMaxLifetime: cfg.MySQL.ConnMaxLifetime.Value(),
			ConnMaxIdleTime: cfg.MySQL.ConnMaxIdleTime.Value(),
			RequestTimeout:  cfg.MySQL.RequestTimeout.Value(),
		})
		if err != nil {
			_ = redisClient.Close()
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		mysqlClient = client
		campusPortalService, err = portal.New(client.DB(), cfg)
		if err != nil {
			return nil, err
		}
		campusFactStore, err := fact.NewMySQLStore(client.DB())
		if err != nil {
			_ = client.Close()
			_ = redisClient.Close()
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		campusFactService, err = fact.NewService(campusFactStore)
		if err != nil {
			_ = client.Close()
			_ = redisClient.Close()
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		campusLearningStore, learningStoreErr := learning.NewMySQLStore(client.DB())
		if learningStoreErr != nil {
			return nil, learningStoreErr
		}
		campusLearningService, learningStoreErr = learning.NewService(campusLearningStore, nil)
		if learningStoreErr != nil {
			return nil, learningStoreErr
		}
		campusReviewService, learningStoreErr = learning.NewReviewService(campusLearningStore)
		if learningStoreErr != nil {
			return nil, learningStoreErr
		}
		campusHITLService, learningStoreErr = learning.NewHITLService(campusLearningStore)
		if learningStoreErr != nil {
			return nil, learningStoreErr
		}
		if cfg.Auth.Enabled {
			campusAuthStore, err := campusauth.NewMySQLStore(client.DB())
			if err != nil {
				_ = client.Close()
				_ = redisClient.Close()
				if elasticsearchClient != nil {
					_ = elasticsearchClient.Close(context.Background())
				}
				return nil, err
			}
			campusAuthService, err = campusauth.NewService(campusAuthStore, campusTokens)
			if err != nil {
				_ = client.Close()
				_ = redisClient.Close()
				if elasticsearchClient != nil {
					_ = elasticsearchClient.Close(context.Background())
				}
				return nil, err
			}
		}
		if campusAuthService != nil {
			worker, parserErr := parser.NewPythonWorker(cfg.CampusIngestion.PythonExecutable, cfg.CampusIngestion.PythonWorkerPath)
			if parserErr != nil {
				return nil, parserErr
			}
			documentParser, parserErr := parser.NewRouter(parser.NewGoParser(), worker)
			if parserErr != nil {
				return nil, parserErr
			}
			documentChunker, parserErr := chunker.New(chunker.Config{TargetSize: cfg.CampusIngestion.ChunkTargetSize,
				MinSize: cfg.CampusIngestion.ChunkMinSize, MaxSize: cfg.CampusIngestion.ChunkMaxSize})
			if parserErr != nil {
				return nil, parserErr
			}
			ingestionService, parserErr := ingestion.NewService(documentParser, documentChunker, campusFactService,
				ingestion.Config{MaxDocumentBytes: cfg.CampusIngestion.MaxDocumentBytes,
					ParserTimeout: cfg.CampusIngestion.ParserTimeout.Value()}, logger)
			if parserErr != nil {
				return nil, parserErr
			}
			campusDocumentService, parserErr = campusadmin.NewService(campusFactService, ingestionService)
			if parserErr != nil {
				return nil, parserErr
			}
		}
		mysqlFeedbackStore, err := feedback.NewMySQLStore(client.DB())
		if err != nil {
			_ = client.Close()
			_ = redisClient.Close()
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		mysqlEvalStore, err := eval.NewMySQLStore(client.DB())
		if err != nil {
			_ = client.Close()
			_ = redisClient.Close()
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		mysqlLongTermStore, err := longterm.NewMySQLStore(client.DB())
		if err != nil {
			_ = client.Close()
			_ = redisClient.Close()
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		longTermMemoryService, err = longterm.NewService(
			mysqlLongTermStore,
			cfg.LongTermMemory.TopK,
		)
		if err != nil {
			_ = client.Close()
			_ = redisClient.Close()
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		mysqlProfileStore, err := profile.NewMySQLStore(client.DB())
		if err != nil {
			_ = client.Close()
			_ = redisClient.Close()
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		profileLoader, err = profile.NewManager(mysqlProfileStore)
		if err != nil {
			_ = client.Close()
			_ = redisClient.Close()
			if elasticsearchClient != nil {
				_ = elasticsearchClient.Close(context.Background())
			}
			return nil, err
		}
		feedbackStore = mysqlFeedbackStore
		evalStore = mysqlEvalStore
		if campusAuthService != nil && elasticsearchClient != nil && embeddingProvider != nil {
			campusRuntime, runtimeErr := buildCampusRuntime(context.Background(), cfg, client.DB(), redisClient,
				elasticsearchClient, campusFactService, campusLearningService, embeddingProvider)
			if runtimeErr != nil {
				return nil, fmt.Errorf("build campus chat runtime: %w", runtimeErr)
			}
			campusChatRuntime, campusMemoryService = campusRuntime.Runtime, campusRuntime.Memory
		}

		// Schema readiness should not prevent the observability demo from
		// starting; request-time stores still return structured unavailable
		// errors when durable state cannot be reached.
		mysqlContext, cancel := context.WithTimeout(context.Background(), cfg.MySQL.RequestTimeout.Value())
		strictCampus := strings.EqualFold(cfg.CampusRelease.Mode, "campus") || strings.EqualFold(cfg.CampusRelease.Mode, "gray")
		if strictCampus && elasticsearchClient != nil {
			if err := readiness.CheckIndexKeys(mysqlContext, elasticsearchClient, cfg.CampusPublishing.IndexName); err != nil {
				cancel()
				return nil, fmt.Errorf("validate Campus index before startup: %w", err)
			}
		}
		schemaCheck := client.EnsureSchema
		if strictCampus {
			schemaCheck = client.VerifySchema
		}
		if err := client.Ping(mysqlContext); err != nil {
			if strictCampus {
				cancel()
				return nil, fmt.Errorf("Campus MySQL unavailable: %w", err)
			}
			logger.Warn("MySQL is not ready; startup will continue", "error", err)
		} else if err := schemaCheck(mysqlContext); err != nil {
			if strictCampus {
				cancel()
				return nil, fmt.Errorf("Campus MySQL schema verification failed; run campus-storage-release -apply-migrations first: %w", err)
			}
			logger.Warn("MySQL application schema is not ready; startup will continue", "error", err)
		}
		cancel()
	}
	feedbackService, err := feedback.NewServiceWithLongTermMemory(
		feedbackStore,
		longTermMemoryService,
	)
	if err != nil {
		return nil, err
	}
	// Single-Agent and Multi-Agent are deliberately separate runners. This keeps
	// the production-style ReAct path stable while the bounded multi-role demo
	// can evolve without changing the public Chat flow.
	agentRunner := buildAgentRunner(
		context.Background(),
		cfg,
		tools,
		logger,
		newOpenAICompatibleModel,
	)
	sharedIntentRecognizer := buildIntentRecognizer(
		context.Background(),
		cfg,
		logger,
		newOpenAICompatibleModel,
	)
	summarizer := buildSessionSummarizer(
		context.Background(),
		cfg,
		logger,
		newOpenAICompatibleModel,
	)
	chatService := applicationchat.NewService(
		agentRunner,
		sessionStore,
		summarizer,
		applicationchat.ServiceConfig{
			RecentWindowSize:   cfg.Session.RecentWindowSize,
			SummaryThreshold:   cfg.Session.SummaryThreshold,
			LongTermMemory:     longTermMemoryService,
			LongTermMemoryTopK: cfg.LongTermMemory.TopK,
			ProfileLoader:      profileLoader,
			KnowledgeRetriever: knowledgeService,
			PreRAGTopK:         cfg.Knowledge.FinalTopK,
			IntentRecognizer:   sharedIntentRecognizer,
		},
	)
	evidenceAgent, err := multiagent.NewEvidenceAgent(
		context.Background(),
		tools,
	)
	if err != nil {
		return nil, err
	}
	knowledgeAgent, err := multiagent.NewKnowledgeAgent(
		context.Background(),
		tools,
		longTermMemoryService,
		cfg.LongTermMemory.TopK,
	)
	if err != nil {
		return nil, err
	}
	knowledgeAgent.WithRetrievalTimeout(cfg.MultiAgent.KnowledgeRetrievalTimeout.Value())
	multiAgentLLM := buildMultiAgentRoleLLM(
		context.Background(),
		cfg,
		logger,
		newOpenAICompatibleModel,
	)
	evidenceAgent.WithLLM(multiAgentLLM)
	knowledgeAgent.WithLLM(multiAgentLLM)
	var multiAgentSynthesizer multiagent.Synthesizer
	if multiAgentLLM != nil {
		multiAgentSynthesizer = multiagent.NewLLMSynthesizer(multiAgentLLM)
	}
	multiAgentOrchestrator := multiagent.NewOrchestrator(
		context.Background(),
		multiagent.NewLLMTriageAgent("checkout", multiAgentLLM),
		evidenceAgent,
		knowledgeAgent,
		multiagent.NewSynthesisAgent(multiAgentSynthesizer),
	).WithRoleAwareRAG(knowledgeService)
	multiAgentService := multiagent.NewService(multiAgentOrchestrator).
		WithIntentRecognizer(sharedIntentRecognizer).
		WithSessionMemory(sessionStore).
		WithTimeout(cfg.MultiAgent.OverallTimeout.Value())
	evalService, err := eval.NewServiceWithRunner(
		evalStore,
		feedbackService,
		newEvalCaseExecutor(chatService),
	)
	if err != nil {
		return nil, err
	}
	readinessProbes := []readiness.Probe{
		readiness.ProbeFunc{ProbeName: "campus_storage_pair", Run: func(ctx context.Context) error {
			if mysqlClient == nil || elasticsearchClient == nil {
				return errors.New("Campus storage unavailable")
			}
			return readiness.CheckStoragePair(ctx, mysqlClient.DB(), elasticsearchClient, cfg.CampusPublishing.IndexName)
		}},
		readiness.ProbeFunc{ProbeName: "mysql_ping", Run: func(ctx context.Context) error {
			if mysqlClient == nil {
				return errors.New("MySQL client unavailable")
			}
			return mysqlClient.Ping(ctx)
		}},
		readiness.ProbeFunc{ProbeName: "redis_ping", Run: func(ctx context.Context) error { return redisClient.Ping(ctx).Err() }},
		readiness.ProbeFunc{ProbeName: "campus_index", Run: func(ctx context.Context) error {
			if elasticsearchClient == nil {
				return errors.New("Elasticsearch client unavailable")
			}
			response, probeErr := elasticsearchClient.Do(ctx, elasticsearchplatform.Request{Method: http.MethodHead,
				Path: "/" + cfg.CampusPublishing.IndexName})
			if probeErr != nil {
				return probeErr
			}
			defer response.Body.Close()
			_, _ = io.Copy(io.Discard, response.Body)
			if response.StatusCode < 200 || response.StatusCode >= 300 {
				return fmt.Errorf("campus index returned HTTP %d", response.StatusCode)
			}
			return nil
		}},
		readiness.ProbeFunc{ProbeName: "stream_group", Run: func(ctx context.Context) error {
			groups, probeErr := redisClient.XInfoGroups(ctx, cfg.CampusPublishing.StreamKey).Result()
			if probeErr != nil {
				return probeErr
			}
			for _, group := range groups {
				if group.Name == cfg.CampusPublishing.ConsumerGroup {
					return nil
				}
			}
			return errors.New("campus stream group unavailable")
		}},
	}
	campusReadiness := readiness.New(cfg, campusgraph.DefaultStrategyVersions(), readinessProbes...)
	if path := strings.TrimSpace(os.Getenv("WATCHOPS_CAMPUS_EMBEDDING_REPORT")); path != "" {
		evidence, err := readiness.ReadEmbeddingGateReport(path)
		if err != nil {
			logger.Warn("Campus embedding release evidence could not be read")
		} else {
			campusReadiness.SetEmbeddingEvidence(evidence)
		}
	}
	if path := strings.TrimSpace(os.Getenv("WATCHOPS_CAMPUS_MODEL_REPORT")); path != "" {
		evidence, err := readiness.ReadModelEvidence(path)
		if err != nil {
			logger.Warn("Campus model release evidence could not be read")
		} else {
			campusReadiness.SetModelEvidence(evidence)
		}
	}
	var chatExecutor handler.CampusChatExecutor
	if campusChatRuntime != nil {
		chatExecutor = campusChatRuntime
		if campusPortalService != nil {
			campusPortalService.SetReplayExecutor(campusChatRuntime)
		}
	}
	var learningAutomation *portal.Service
	if campusChatRuntime != nil && campusPortalService != nil {
		learningAutomation = campusPortalService
		if os.Getenv("WATCHOPS_CAMPUS_LEARNING_AUTOMATION") == "true" {
			learningAutomation.EnableLearningAutomation()
		}
	}
	router := httptransport.NewRouter(
		logger,
		cfg.Telemetry.ServiceName,
		httptransport.RouterDependencies{
			Chat:                       chatService,
			MultiAgent:                 multiAgentService,
			Knowledge:                  knowledgeService,
			Feedback:                   feedbackService,
			Eval:                       evalService,
			Metrics:                    metricsHandler,
			CampusAuth:                 campusAuthService,
			Departments:                campusFactService,
			CampusDocuments:            campusDocumentService,
			CampusMaxDocumentBytes:     cfg.CampusIngestion.MaxDocumentBytes,
			CampusFeedback:             campusLearningService,
			CampusFeedbackCutover:      campusLearningService != nil && campusAuthService != nil,
			CampusReview:               campusReviewService,
			CampusHITL:                 campusHITLService,
			CampusHITLRecorder:         campusHITLService,
			CampusChat:                 chatExecutor,
			CampusOnly:                 strings.EqualFold(strings.TrimSpace(cfg.CampusRelease.Mode), "campus"),
			CampusConversation:         campusConversations,
			CampusConversationRecorder: campusConversations,
			CampusMemory:               campusMemoryService,
			CampusPortal:               campusPortalService,
			CampusReadiness:            campusReadiness,
		},
	)

	return &App{
		server: &http.Server{
			Addr:              cfg.Server.Address,
			Handler:           router,
			ReadHeaderTimeout: cfg.Server.ReadHeaderTimeout.Value(),
			ReadTimeout:       cfg.Server.ReadTimeout.Value(),
			WriteTimeout:      cfg.Server.WriteTimeout.Value(),
			IdleTimeout:       cfg.Server.IdleTimeout.Value(),
			MaxHeaderBytes:    cfg.Server.MaxHeaderBytes,
		},
		logger:              logger,
		redisClient:         redisClient,
		elasticsearchClient: elasticsearchClient,
		mysqlClient:         mysqlClient,
		shutdownTimeout:     cfg.Server.ShutdownTimeout.Value(),
		learningAutomation:  learningAutomation,
	}, nil
}

func (a *App) Run(ctx context.Context) error {
	defer func() {
		if err := a.redisClient.Close(); err != nil {
			a.logger.Warn("failed to close Redis client", "error", err)
		}
		if a.elasticsearchClient != nil {
			if err := a.elasticsearchClient.Close(context.Background()); err != nil {
				a.logger.Warn("failed to close Elasticsearch client", "error", err)
			}
		}
		if a.mysqlClient != nil {
			if err := a.mysqlClient.Close(); err != nil {
				a.logger.Warn("failed to close MySQL client", "error", err)
			}
		}
	}()
	if a.learningAutomation != nil {
		workerCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			var workers sync.WaitGroup
			workers.Add(1)
			go func() { defer workers.Done(); a.learningAutomation.RunRegressionJobs(workerCtx, a.logger) }()
			a.learningAutomation.RunLearningAutomation(workerCtx, a.logger)
			workers.Wait()
		}()
		defer func() {
			stop()
			<-done
		}()
	}

	serverError := make(chan error, 1)
	go func() {
		a.logger.Info("HTTP server starting", "address", a.server.Addr)
		serverError <- a.server.ListenAndServe()
	}()

	select {
	case err := <-serverError:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		a.logger.Info("HTTP server shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.shutdownTimeout)
	defer cancel()
	if err := a.server.Shutdown(shutdownCtx); err != nil {
		return err
	}

	err := <-serverError
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	a.logger.Info("HTTP server stopped")
	return nil
}
