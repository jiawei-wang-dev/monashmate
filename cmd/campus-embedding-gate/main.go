package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/readiness"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval/evaluation"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
)

const reportSchemaVersion = "gate-11a6-siliconflow-bge-m3-v1"

type durationMetrics struct {
	Count     int     `json:"count"`
	AverageMS float64 `json:"average_ms"`
	P95MS     float64 `json:"p95_ms"`
	TotalMS   float64 `json:"total_ms"`
}

type experimentReport struct {
	evaluation.Metrics
	RetrievalLatency durationMetrics `json:"retrieval_latency"`
}

type gateReport struct {
	SchemaVersion       string                          `json:"schema_version"`
	GeneratedAt         time.Time                       `json:"generated_at"`
	EmbeddingGate       readiness.EmbeddingGateEvidence `json:"embedding_gate"`
	EmbeddingLatency    durationMetrics                 `json:"embedding_latency"`
	ProviderFailureRate float64                         `json:"provider_failure_rate"`
	Experiments         map[string]experimentReport     `json:"experiments"`
}

type observedEmbedder struct {
	delegate embedding.Provider
	mu       sync.Mutex
	latency  []time.Duration
	calls    int
	failures int
}

func (p *observedEmbedder) Dimension() int { return p.delegate.Dimension() }

func (p *observedEmbedder) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	started := time.Now()
	vectors, err := p.delegate.Embed(ctx, inputs)
	p.mu.Lock()
	p.calls++
	p.latency = append(p.latency, time.Since(started))
	if err != nil {
		p.failures++
	}
	p.mu.Unlock()
	return vectors, err
}

func (p *observedEmbedder) snapshot() (int, int, []time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls, p.failures, append([]time.Duration(nil), p.latency...)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", configPathFromEnvironment(), "path to JSON configuration")
	datasetPath := flag.String("dataset", "testdata/eval/real_document_qa.json", "campus QA dataset")
	reportPath := flag.String("report", "", "optional JSON report destination")
	asOfValue := flag.String("as-of", "", "RFC3339 fact validity time; defaults to current UTC time")
	expectedDocuments := flag.Int("expected-documents", 7, "expected controlled corpus document count")
	expectedChunks := flag.Int("expected-chunks", 34, "expected controlled corpus chunk count")
	expectedCases := flag.Int("expected-cases", 10, "expected controlled evaluation case count")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	if err := validateGateConfiguration(cfg); err != nil {
		return err
	}
	apiKey := strings.TrimSpace(os.Getenv(cfg.Embedding.APIKeyEnv))
	if apiKey == "" {
		return fmt.Errorf("real embedding gate BLOCKED: credential %s is unavailable", cfg.Embedding.APIKeyEnv)
	}
	provider, err := embedding.NewOpenAICompatible(embedding.OpenAICompatibleConfig{
		BaseURL: cfg.Embedding.BaseURL, APIKey: apiKey, Model: cfg.Embedding.Model,
		Dimension: cfg.Embedding.Dimension, Timeout: cfg.Embedding.RequestTimeout.Value(),
	})
	if err != nil {
		return err
	}
	observed := &observedEmbedder{delegate: provider}

	driverConfig, err := mysqldriver.ParseDSN(cfg.MySQL.DSN)
	if err != nil {
		return fmt.Errorf("parse MySQL DSN: %w", err)
	}
	if !strings.Contains(strings.ToLower(driverConfig.DBName), "test") {
		return fmt.Errorf("real embedding gate refuses non-test MySQL database %q", driverConfig.DBName)
	}
	driverConfig.ParseTime = true
	if driverConfig.Timeout == 0 {
		driverConfig.Timeout = cfg.MySQL.RequestTimeout.Value()
	}
	if driverConfig.ReadTimeout == 0 {
		driverConfig.ReadTimeout = cfg.MySQL.RequestTimeout.Value()
	}
	if driverConfig.WriteTimeout == 0 {
		driverConfig.WriteTimeout = cfg.MySQL.RequestTimeout.Value()
	}
	db, err := sql.Open("mysql", driverConfig.FormatDSN())
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(cfg.MySQL.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MySQL.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.MySQL.ConnMaxLifetime.Value())
	defer db.Close()
	if err := db.PingContext(context.Background()); err != nil {
		return fmt.Errorf("ping controlled MySQL: %w", err)
	}
	factStore, err := fact.NewMySQLStore(db)
	if err != nil {
		return err
	}
	facts, err := fact.NewService(factStore)
	if err != nil {
		return err
	}
	publishingStore, err := publishing.NewMySQLStore(db)
	if err != nil {
		return err
	}

	esClient, err := elasticsearchplatform.New(elasticsearchplatform.Config{Addresses: cfg.Elasticsearch.Addresses,
		Username: cfg.Elasticsearch.Username, Password: cfg.Elasticsearch.Password,
		RequestTimeout: cfg.Elasticsearch.RequestTimeout.Value()})
	if err != nil {
		return err
	}
	defer esClient.Close(context.Background())
	indexStore, err := publishing.NewElasticsearchStoreWithVector(esClient, cfg.CampusPublishing.IndexName, cfg.Embedding.Dimension)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if err := indexStore.EnsureIndex(ctx); err != nil {
		return fmt.Errorf("ensure BGE-M3 v3 index: %w", err)
	}

	asOf, err := parseAsOf(*asOfValue)
	if err != nil {
		return err
	}
	targets, err := publishingStore.ListCurrentRebuildTargets(ctx, asOf)
	if err != nil {
		return err
	}
	documents := make(map[string]struct{}, len(targets))
	chunkCount := 0
	for _, target := range targets {
		documents[target.DocumentID] = struct{}{}
		chunkCount += target.ChunkCount
	}
	if len(documents) != *expectedDocuments || chunkCount != *expectedChunks {
		return fmt.Errorf("controlled MySQL corpus = %d documents / %d chunks, want %d / %d",
			len(documents), chunkCount, *expectedDocuments, *expectedChunks)
	}
	rebuilder, err := publishing.NewRebuilder(publishingStore, indexStore, observed,
		publishing.EmbeddingOptions{Model: cfg.Embedding.Model, Dimension: cfg.Embedding.Dimension,
			BatchSize: cfg.CampusPublishing.EmbeddingBatchSize}, cfg.CampusPublishing.BulkSize)
	if err != nil {
		return err
	}
	// Two identical passes are intentional: stable chunk IDs plus Bulk index
	// actions must make the authoritative rebuild idempotent.
	for pass := 0; pass < 2; pass++ {
		for _, target := range targets {
			if err := rebuilder.RebuildVersion(ctx, target.VersionID); err != nil {
				return fmt.Errorf("rebuild version %s pass %d: %w", target.VersionID, pass+1, err)
			}
		}
	}
	totalIndexed, err := indexStore.CountAll(ctx)
	if err != nil {
		return err
	}
	metadataCount, err := indexStore.CountByEmbeddingMetadata(ctx, cfg.Embedding.Model, cfg.Embedding.Dimension,
		publishing.EmbeddingInputVersionV1)
	if err != nil {
		return err
	}
	if totalIndexed != int64(chunkCount) || metadataCount != int64(chunkCount) {
		return fmt.Errorf("v3 index validation failed: total=%d matching_embedding_metadata=%d MySQL=%d",
			totalIndexed, metadataCount, chunkCount)
	}

	candidateStore, err := retrieval.NewElasticsearchStore(esClient, cfg.CampusPublishing.IndexName,
		cfg.Embedding.Model, cfg.Embedding.Dimension)
	if err != nil {
		return err
	}
	dataset, err := os.Open(*datasetPath)
	if err != nil {
		return err
	}
	defer dataset.Close()
	cases, err := evaluation.Load(dataset)
	if err != nil {
		return err
	}
	if len(cases) != *expectedCases {
		return fmt.Errorf("controlled evaluation cases = %d, want %d", len(cases), *expectedCases)
	}
	ruleFallback, err := rerank.NewComposite(nil, rerank.NewRuleBased())
	if err != nil {
		return err
	}
	type experiment struct {
		name   string
		mode   retrieval.Mode
		ranker rerank.Reranker
	}
	experiments := []experiment{{name: "bm25", mode: retrieval.ModeBM25},
		{name: "dense", mode: retrieval.ModeDense},
		{name: "hybrid_pre_rerank", mode: retrieval.ModeHybrid},
		{name: "hybrid_rerank", mode: retrieval.ModeHybrid, ranker: ruleFallback}}
	output := make(map[string]experimentReport, len(experiments))
	gateMetrics := make(map[string]readiness.EmbeddingGateMetric, len(experiments))
	for _, experiment := range experiments {
		service, err := retrieval.NewService(candidateStore, facts, observed, experiment.ranker, retrieval.Config{
			Mode: experiment.mode, BM25TopK: cfg.CampusRetrieval.BM25TopK,
			DenseTopK: cfg.CampusRetrieval.DenseTopK, FusionTopK: cfg.CampusRetrieval.FusionTopK,
			RerankTopK: cfg.CampusRetrieval.RerankTopK, FinalTopN: cfg.CampusRetrieval.FinalTopN,
			RRFK: cfg.CampusRetrieval.RRFK, EmbeddingModel: cfg.Embedding.Model,
			EmbeddingDimension: cfg.Embedding.Dimension,
		})
		if err != nil {
			return err
		}
		results := make(map[string][]retrieval.Result, len(cases))
		latencies := make([]time.Duration, 0, len(cases))
		for _, item := range cases {
			started := time.Now()
			response, err := service.Retrieve(ctx, retrieval.Request{Query: item.Query,
				AllowedDepartments: []fact.DepartmentID{item.DepartmentID}, AsOf: asOf, Mode: experiment.mode})
			latencies = append(latencies, time.Since(started))
			if err != nil {
				return fmt.Errorf("%s case %s: %w", experiment.name, item.ID, err)
			}
			results[item.ID] = response.Results
		}
		metrics := evaluation.Calculate(cases, results)
		output[experiment.name] = experimentReport{Metrics: metrics, RetrievalLatency: summarizeDurations(latencies)}
		gateMetrics[experiment.name] = readiness.EmbeddingGateMetric{RecallAt5: metrics.RecallAt5, MRR: metrics.MRR, NDCGAt5: metrics.NDCGAt5}
	}
	calls, failures, embeddingLatencies := observed.snapshot()
	if calls == 0 || failures != 0 {
		return fmt.Errorf("real embedding provider calls=%d failures=%d", calls, failures)
	}
	report := gateReport{SchemaVersion: reportSchemaVersion, GeneratedAt: time.Now().UTC(),
		EmbeddingGate: readiness.EmbeddingGateEvidence{State: readiness.GatePass,
			Reason:   "real SiliconFlow BGE-M3 rebuild and controlled retrieval evaluation completed",
			Provider: cfg.Embedding.Provider, Model: cfg.Embedding.Model, Dimension: cfg.Embedding.Dimension,
			Index: cfg.CampusPublishing.IndexName, InputVersion: publishing.EmbeddingInputVersionV1,
			RealProvider: true, ProviderCalls: calls, ProviderFailures: failures,
			DocumentCount: len(documents), VersionCount: len(targets), ChunkCount: chunkCount,
			EvaluationCases: len(cases), CompletedAt: time.Now().UTC(), RetrievalMetrics: gateMetrics},
		EmbeddingLatency:    summarizeDurations(embeddingLatencies),
		ProviderFailureRate: float64(failures) / float64(calls), Experiments: output}
	return writeReport(report, *reportPath)
}

func validateGateConfiguration(cfg config.Config) error {
	if !cfg.Embedding.Enabled || !strings.EqualFold(strings.TrimSpace(cfg.Embedding.Provider), "openai_compatible") ||
		strings.TrimSpace(cfg.Embedding.Model) != "BAAI/bge-m3" || cfg.Embedding.Dimension != 1024 {
		return fmt.Errorf("real embedding gate requires enabled openai_compatible BAAI/bge-m3 with dimension 1024")
	}
	parsed, err := url.Parse(strings.TrimSpace(cfg.Embedding.BaseURL))
	if err != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, "api.siliconflow.cn") ||
		strings.TrimRight(parsed.Path, "/") != "/v1" {
		return fmt.Errorf("real embedding gate requires SiliconFlow base URL https://api.siliconflow.cn/v1")
	}
	index := strings.ToLower(strings.TrimSpace(cfg.CampusPublishing.IndexName))
	if !strings.Contains(index, "v3") || !strings.Contains(index, "test") || strings.Contains(index, "v2") {
		return fmt.Errorf("real embedding gate requires an isolated v3 test index, got %q", cfg.CampusPublishing.IndexName)
	}
	if !cfg.MySQL.Enabled || !cfg.Elasticsearch.Enabled {
		return fmt.Errorf("real embedding gate requires enabled MySQL and Elasticsearch")
	}
	return nil
}

func parseAsOf(value string) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Now().UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse as-of time: %w", err)
	}
	return parsed.UTC(), nil
}

func summarizeDurations(values []time.Duration) durationMetrics {
	if len(values) == 0 {
		return durationMetrics{}
	}
	ordered := append([]time.Duration(nil), values...)
	sort.Slice(ordered, func(left, right int) bool { return ordered[left] < ordered[right] })
	total := time.Duration(0)
	for _, value := range ordered {
		total += value
	}
	index := (95*len(ordered) + 99) / 100
	if index > 0 {
		index--
	}
	return durationMetrics{Count: len(ordered), AverageMS: float64(total) / float64(time.Millisecond) / float64(len(ordered)),
		P95MS: float64(ordered[index]) / float64(time.Millisecond), TotalMS: float64(total) / float64(time.Millisecond)}
}

func writeReport(report gateReport, path string) error {
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if strings.TrimSpace(path) == "" {
		_, err = os.Stdout.Write(encoded)
		return err
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		return fmt.Errorf("write real embedding gate report: %w", err)
	}
	fmt.Printf("real embedding gate report written to %s\n", path)
	return nil
}

func configPathFromEnvironment() string {
	if value := os.Getenv("WATCHOPS_CONFIG_FILE"); value != "" {
		return value
	}
	return "configs/config.json"
}
