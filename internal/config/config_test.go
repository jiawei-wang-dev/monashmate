package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadAppliesFileThenEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	content := []byte(`{
		"server": {"address": ":9000", "read_timeout": "20s"},
		"log": {"level": "warn"}
	}`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WATCHOPS_SERVER_ADDRESS", ":9100")
	t.Setenv("WATCHOPS_LOG_LEVEL", "debug")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Server.Address != ":9100" {
		t.Fatalf("Server.Address = %q, want %q", cfg.Server.Address, ":9100")
	}
	if cfg.Server.ReadTimeout.Value() != 20*time.Second {
		t.Fatalf("Server.ReadTimeout = %s, want 20s", cfg.Server.ReadTimeout.Value())
	}
	if cfg.Log.Level != "debug" {
		t.Fatalf("Log.Level = %q, want debug", cfg.Log.Level)
	}
}

func TestProductionBoundaryDefaultsAndEnvironmentOverride(t *testing.T) {
	cfg := Default()
	if cfg.Server.MaxHeaderBytes != 1<<20 || cfg.MySQL.ConnMaxIdleTime.Value() != 5*time.Minute {
		t.Fatalf("unexpected hardening defaults: server=%#v mysql=%#v", cfg.Server, cfg.MySQL)
	}
	t.Setenv("WATCHOPS_SERVER_MAX_HEADER_BYTES", "524288")
	t.Setenv("WATCHOPS_MYSQL_CONN_MAX_IDLE_TIME", "2m")
	if err := applyEnvironment(&cfg); err != nil {
		t.Fatalf("apply environment: %v", err)
	}
	if cfg.Server.MaxHeaderBytes != 524288 || cfg.MySQL.ConnMaxIdleTime.Value() != 2*time.Minute {
		t.Fatalf("hardening environment overrides not applied: server=%#v mysql=%#v", cfg.Server, cfg.MySQL)
	}
}

func TestRuntimeMetricsDefaultsAndEnvironmentOverride(t *testing.T) {
	cfg := Default()
	if !cfg.RuntimeMetrics.Enabled {
		t.Fatal("expected runtime metrics to be enabled by default")
	}

	t.Setenv("WATCHOPS_RUNTIME_METRICS_ENABLED", "false")
	if err := applyEnvironment(&cfg); err != nil {
		t.Fatalf("apply environment: %v", err)
	}
	if cfg.RuntimeMetrics.Enabled {
		t.Fatal("expected environment to disable runtime metrics")
	}
}

func TestIntentRuleConfidenceDefaultAndEnvironmentOverride(t *testing.T) {
	cfg := Default()
	if cfg.Intent.MinRuleConfidence != 0.75 {
		t.Fatalf(
			"Intent.MinRuleConfidence=%v want=0.75",
			cfg.Intent.MinRuleConfidence,
		)
	}

	t.Setenv("WATCHOPS_INTENT_MIN_RULE_CONFIDENCE", "0.82")
	if err := applyEnvironment(&cfg); err != nil {
		t.Fatalf("apply environment: %v", err)
	}
	if cfg.Intent.MinRuleConfidence != 0.82 {
		t.Fatalf(
			"Intent.MinRuleConfidence=%v want=0.82",
			cfg.Intent.MinRuleConfidence,
		)
	}
}

func TestLongTermMemoryDefaultsAndEnvironmentOverride(t *testing.T) {
	cfg := Default()
	if cfg.LongTermMemory.TopK != 3 {
		t.Fatalf("LongTermMemory.TopK = %d, want 3", cfg.LongTermMemory.TopK)
	}

	t.Setenv("WATCHOPS_LONG_TERM_MEMORY_TOP_K", "5")
	if err := applyEnvironment(&cfg); err != nil {
		t.Fatalf("apply environment: %v", err)
	}
	if cfg.LongTermMemory.TopK != 5 {
		t.Fatalf("LongTermMemory.TopK = %d, want 5", cfg.LongTermMemory.TopK)
	}
}

func TestCampusMemoryDefaults(t *testing.T) {
	cfg := Default()
	if cfg.CampusMemory.SessionFocusTTL.Value() != 24*time.Hour ||
		cfg.CampusMemory.MaxEpisodicCandidates != 5 || cfg.CampusMemory.MaxUserMemoryCandidates != 5 ||
		cfg.CampusMemory.MaxOrganizationCandidates != 5 || cfg.CampusMemory.ContextMaxCharacters != 12000 ||
		cfg.CampusMemory.SingleMemoryItemMaxRunes != 1200 {
		t.Fatalf("unexpected campus memory defaults: %#v", cfg.CampusMemory)
	}
}

func TestCampusReleaseDefaultsAndEnvironmentOverride(t *testing.T) {
	cfg := Default()
	if cfg.CampusRelease.Mode != "legacy" || cfg.CampusRelease.GrayPercent != 0 || !cfg.CampusRelease.KillSwitch {
		t.Fatalf("unexpected fail-safe campus release defaults: %#v", cfg.CampusRelease)
	}

	t.Setenv("WATCHOPS_CAMPUS_RELEASE_MODE", "shadow")
	t.Setenv("WATCHOPS_CAMPUS_GRAY_PERCENT", "0")
	t.Setenv("WATCHOPS_CAMPUS_KILL_SWITCH", "false")
	if err := applyEnvironment(&cfg); err != nil {
		t.Fatalf("apply environment: %v", err)
	}
	if cfg.CampusRelease.Mode != "shadow" || cfg.CampusRelease.GrayPercent != 0 || cfg.CampusRelease.KillSwitch {
		t.Fatalf("unexpected campus release environment override: %#v", cfg.CampusRelease)
	}
}

func TestCampusReleaseFailsClosedWithoutCoreDependencies(t *testing.T) {
	cfg := Default()
	cfg.CampusRelease.Mode = "campus"
	cfg.CampusRelease.KillSwitch = false
	if err := cfg.Validate(); err == nil {
		t.Fatal("campus release without core dependencies unexpectedly validated")
	}
}

func TestLoadRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"unknown": true}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(path); err == nil {
		t.Fatal("Load() error = nil, want an unknown-field error")
	}
}

func TestLocalDemoExampleIsValid(t *testing.T) {
	path := filepath.Join("..", "..", "configs", "config.example.json")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q) error = %v", path, err)
	}
	if !cfg.Elasticsearch.Enabled || !cfg.MySQL.Enabled || !cfg.Telemetry.Enabled {
		t.Fatalf("local demo dependencies are not enabled: %#v", cfg)
	}
	if cfg.LLM.Enabled || cfg.Agent.Mode != "deterministic" {
		t.Fatalf("local demo must not require an LLM: Agent=%#v LLM=%#v", cfg.Agent, cfg.LLM)
	}
	if cfg.Logs.Backend != "elasticsearch" || !cfg.Logs.FallbackToMock {
		t.Fatalf("local demo logs config = %#v, want Elasticsearch with mock fallback", cfg.Logs)
	}
	if cfg.Metrics.Backend != "prometheus" || !cfg.Metrics.FallbackToMock {
		t.Fatalf("local demo metrics config = %#v, want Prometheus with mock fallback", cfg.Metrics)
	}
	if cfg.Traces.Backend != "jaeger" || !cfg.Traces.FallbackToMock {
		t.Fatalf("local demo traces config = %#v, want Jaeger with mock fallback", cfg.Traces)
	}
}

func TestDefaultLogsConfigurationUsesMock(t *testing.T) {
	cfg := Default()

	if cfg.Logs.Backend != "mock" ||
		cfg.Logs.Index != "watchops_logs" ||
		!cfg.Logs.FallbackToMock ||
		cfg.Logs.DefaultLimit != 20 {
		t.Fatalf("Logs config = %#v", cfg.Logs)
	}
}

func TestLoadAppliesLogsEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHOPS_LOGS_BACKEND", "elasticsearch")
	t.Setenv("WATCHOPS_LOGS_INDEX", "logs_test")
	t.Setenv("WATCHOPS_LOGS_FALLBACK_TO_MOCK", "false")
	t.Setenv("WATCHOPS_LOGS_DEFAULT_LIMIT", "35")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Logs.Backend != "elasticsearch" ||
		cfg.Logs.Index != "logs_test" ||
		cfg.Logs.FallbackToMock ||
		cfg.Logs.DefaultLimit != 35 {
		t.Fatalf("Logs config = %#v", cfg.Logs)
	}
}

func TestDefaultMetricsConfigurationUsesMock(t *testing.T) {
	cfg := Default()

	if cfg.Metrics.Backend != "mock" ||
		cfg.Metrics.BaseURL != "http://localhost:9090" ||
		!cfg.Metrics.FallbackToMock ||
		cfg.Metrics.DefaultStep.Value() != 30*time.Second ||
		cfg.Metrics.RequestTimeout.Value() != 3*time.Second ||
		cfg.Metrics.Queries["checkout_error_rate"] != "watchops_checkout_error_rate" {
		t.Fatalf("Metrics config = %#v", cfg.Metrics)
	}
}

func TestDefaultMCPConfigurationIsDisabled(t *testing.T) {
	cfg := Default()

	if cfg.MCP.Enabled ||
		cfg.MCP.ServerURL != "http://localhost:8081" ||
		cfg.MCP.Timeout.Value() != 10*time.Second {
		t.Fatalf("MCP config = %#v", cfg.MCP)
	}
}

func TestLoadAppliesMetricsEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHOPS_METRICS_BACKEND", "prometheus")
	t.Setenv("WATCHOPS_METRICS_BASE_URL", "http://prometheus:9090")
	t.Setenv("WATCHOPS_METRICS_FALLBACK_TO_MOCK", "false")
	t.Setenv("WATCHOPS_METRICS_DEFAULT_STEP", "15s")
	t.Setenv("WATCHOPS_METRICS_REQUEST_TIMEOUT", "750ms")
	t.Setenv("WATCHOPS_METRICS_QUERY_CHECKOUT_ERROR_RATE", "custom_checkout_error_rate")
	t.Setenv("WATCHOPS_MCP_ENABLED", "true")
	t.Setenv("WATCHOPS_MCP_SERVER_URL", "http://prometheus-mcp:8081")
	t.Setenv("WATCHOPS_MCP_TIMEOUT", "2s")
	t.Setenv("MCP_SERVER_URL", "http://unprefixed-prometheus-mcp:8081")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Metrics.Backend != "prometheus" ||
		cfg.Metrics.BaseURL != "http://prometheus:9090" ||
		cfg.Metrics.FallbackToMock ||
		cfg.Metrics.DefaultStep.Value() != 15*time.Second ||
		cfg.Metrics.RequestTimeout.Value() != 750*time.Millisecond ||
		cfg.Metrics.Queries["checkout_error_rate"] != "custom_checkout_error_rate" {
		t.Fatalf("Metrics config = %#v", cfg.Metrics)
	}
	if !cfg.MCP.Enabled ||
		cfg.MCP.ServerURL != "http://unprefixed-prometheus-mcp:8081" ||
		cfg.MCP.Timeout.Value() != 2*time.Second {
		t.Fatalf("MCP config = %#v", cfg.MCP)
	}
}

func TestDefaultTracesConfigurationUsesMock(t *testing.T) {
	cfg := Default()

	if cfg.Traces.Backend != "mock" ||
		cfg.Traces.BaseURL != "http://localhost:16686" ||
		!cfg.Traces.FallbackToMock ||
		cfg.Traces.DefaultLimit != 10 ||
		cfg.Traces.RequestTimeout.Value() != 3*time.Second ||
		cfg.Traces.DefaultService != "watchops-lite" {
		t.Fatalf("Traces config = %#v", cfg.Traces)
	}
}

func TestLoadAppliesTracesEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHOPS_TRACES_BACKEND", "jaeger")
	t.Setenv("WATCHOPS_TRACES_BASE_URL", "http://jaeger:16686")
	t.Setenv("WATCHOPS_TRACES_FALLBACK_TO_MOCK", "false")
	t.Setenv("WATCHOPS_TRACES_DEFAULT_LIMIT", "25")
	t.Setenv("WATCHOPS_TRACES_REQUEST_TIMEOUT", "750ms")
	t.Setenv("WATCHOPS_TRACES_DEFAULT_SERVICE", "watchops-api")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Traces.Backend != "jaeger" ||
		cfg.Traces.BaseURL != "http://jaeger:16686" ||
		cfg.Traces.FallbackToMock ||
		cfg.Traces.DefaultLimit != 25 ||
		cfg.Traces.RequestTimeout.Value() != 750*time.Millisecond ||
		cfg.Traces.DefaultService != "watchops-api" {
		t.Fatalf("Traces config = %#v", cfg.Traces)
	}
}

func TestLoadAppliesRedisAndSessionEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WATCHOPS_REDIS_ADDRESS", "redis.internal:6380")
	t.Setenv("WATCHOPS_REDIS_DB", "2")
	t.Setenv("WATCHOPS_REDIS_DIAL_TIMEOUT", "750ms")
	t.Setenv("WATCHOPS_SESSION_RECENT_WINDOW_SIZE", "20")
	t.Setenv("WATCHOPS_SESSION_SUMMARY_THRESHOLD", "16")
	t.Setenv("WATCHOPS_SESSION_TTL", "48h")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Redis.Address != "redis.internal:6380" ||
		cfg.Redis.DB != 2 ||
		cfg.Redis.DialTimeout.Value() != 750*time.Millisecond {
		t.Fatalf("Redis config = %#v, want environment overrides", cfg.Redis)
	}
	if cfg.Session.RecentWindowSize != 20 ||
		cfg.Session.SummaryThreshold != 16 ||
		cfg.Session.TTL.Value() != 48*time.Hour {
		t.Fatalf("Session config = %#v, want environment overrides", cfg.Session)
	}
}

func TestLoadReadsSecretsFromMountedFiles(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.json")
	if err := os.WriteFile(configPath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(directory, "redis-password")
	if err := os.WriteFile(secretPath, []byte("mounted-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHOPS_REDIS_PASSWORD_FILE", secretPath)

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Redis.Password != "mounted-secret" {
		t.Fatalf("Redis password was not read from mounted secret")
	}
}

func TestLoadRejectsAmbiguousOrEmptyMountedSecrets(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.json")
	if err := os.WriteFile(configPath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(directory, "secret")
	if err := os.WriteFile(secretPath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHOPS_AUTH_HMAC_SECRET", "inline-secret")
	t.Setenv("WATCHOPS_AUTH_HMAC_SECRET_FILE", secretPath)
	if _, err := Load(configPath); err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("Load() error = %v, want mutually exclusive secret sources", err)
	}

	t.Setenv("WATCHOPS_AUTH_HMAC_SECRET", "")
	t.Setenv("WATCHOPS_AUTH_HMAC_SECRET_FILE", "")
	emptyPath := filepath.Join(directory, "empty")
	if err := os.WriteFile(emptyPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHOPS_REDIS_PASSWORD_FILE", emptyPath)
	if _, err := Load(configPath); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Fatalf("Load() error = %v, want empty mounted secret error", err)
	}
}

func TestCampusPublishingDefaultsAndEnvironment(t *testing.T) {
	cfg := Default()
	if cfg.CampusPublishing.OutboxRelayEnabled || cfg.CampusPublishing.IndexWorkerEnabled ||
		cfg.CampusPublishing.IndexName != "monashmate-campus-chunks-v3" ||
		cfg.CampusPublishing.StreamKey != "campus:index:stream" ||
		cfg.CampusPublishing.ConsumerGroup != "campus-index-workers" {
		t.Fatalf("CampusPublishing config = %#v", cfg.CampusPublishing)
	}
	t.Setenv("WATCHOPS_CAMPUS_OUTBOX_RELAY_ENABLED", "true")
	t.Setenv("WATCHOPS_CAMPUS_INDEX_WORKER_ENABLED", "true")
	t.Setenv("WATCHOPS_CAMPUS_INDEX_NAME", "campus-test-index")
	t.Setenv("WATCHOPS_CAMPUS_STREAM_KEY", "campus:test:stream")
	t.Setenv("WATCHOPS_CAMPUS_MAX_ATTEMPTS", "7")
	t.Setenv("WATCHOPS_CAMPUS_CLAIM_IDLE_TIMEOUT", "45s")
	if err := applyEnvironment(&cfg); err != nil {
		t.Fatal(err)
	}
	cfg.MySQL.Enabled = true
	cfg.Elasticsearch.Enabled = true
	cfg.Embedding.Enabled = true
	cfg.Embedding.BaseURL = "https://embedding.test/v1"
	cfg.Embedding.Model = "embed-test"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if !cfg.CampusPublishing.OutboxRelayEnabled || !cfg.CampusPublishing.IndexWorkerEnabled ||
		cfg.CampusPublishing.IndexName != "campus-test-index" ||
		cfg.CampusPublishing.StreamKey != "campus:test:stream" ||
		cfg.CampusPublishing.MaxAttempts != 7 ||
		cfg.CampusPublishing.ClaimIdleTimeout.Value() != 45*time.Second {
		t.Fatalf("CampusPublishing config = %#v", cfg.CampusPublishing)
	}
}

func TestCampusRetrievalDefaultsAndEnvironment(t *testing.T) {
	cfg := Default()
	if cfg.CampusRetrieval.Mode != "hybrid" || cfg.CampusRetrieval.BM25TopK != 20 ||
		cfg.CampusRetrieval.DenseTopK != 20 || cfg.CampusRetrieval.FinalTopN != 5 ||
		cfg.CampusPublishing.EmbeddingBatchSize != 32 {
		t.Fatalf("CampusRetrieval=%#v CampusPublishing=%#v", cfg.CampusRetrieval, cfg.CampusPublishing)
	}
	t.Setenv("WATCHOPS_CAMPUS_RETRIEVAL_MODE", "bm25")
	t.Setenv("WATCHOPS_CAMPUS_BM25_TOP_K", "9")
	t.Setenv("WATCHOPS_CAMPUS_FINAL_TOP_N", "3")
	t.Setenv("WATCHOPS_CAMPUS_EMBEDDING_BATCH_SIZE", "7")
	if err := applyEnvironment(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.CampusRetrieval.Mode != "bm25" || cfg.CampusRetrieval.BM25TopK != 9 ||
		cfg.CampusRetrieval.FinalTopN != 3 || cfg.CampusPublishing.EmbeddingBatchSize != 7 {
		t.Fatalf("CampusRetrieval=%#v CampusPublishing=%#v", cfg.CampusRetrieval, cfg.CampusPublishing)
	}
}

func TestCampusOutboxRelayDoesNotRequireElasticsearch(t *testing.T) {
	cfg := Default()
	cfg.MySQL.Enabled = true
	cfg.CampusPublishing.OutboxRelayEnabled = true
	if err := cfg.Validate(); err != nil {
		t.Fatalf("relay-only Validate() error = %v", err)
	}
	cfg.CampusPublishing.IndexWorkerEnabled = true
	if err := cfg.Validate(); err == nil {
		t.Fatal("worker Validate() error = nil without Elasticsearch")
	}
}

func TestCampusIngestionEnvironmentOverridesAndValidation(t *testing.T) {
	t.Setenv("WATCHOPS_CAMPUS_MAX_DOCUMENT_BYTES", "4096")
	t.Setenv("WATCHOPS_CAMPUS_PARSER_TIMEOUT", "12s")
	t.Setenv("WATCHOPS_CAMPUS_CHUNK_MIN_SIZE", "100")
	t.Setenv("WATCHOPS_CAMPUS_CHUNK_TARGET_SIZE", "200")
	t.Setenv("WATCHOPS_CAMPUS_CHUNK_MAX_SIZE", "300")
	t.Setenv("WATCHOPS_CAMPUS_PARSER_PYTHON", "/tmp/venv/bin/python")
	t.Setenv("WATCHOPS_CAMPUS_PARSER_WORKER_PATH", "/tmp/parser.py")
	cfg := Default()
	if err := applyEnvironment(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.CampusIngestion.MaxDocumentBytes != 4096 || cfg.CampusIngestion.ParserTimeout.Value() != 12*time.Second ||
		cfg.CampusIngestion.ChunkMinSize != 100 || cfg.CampusIngestion.ChunkTargetSize != 200 || cfg.CampusIngestion.ChunkMaxSize != 300 ||
		cfg.CampusIngestion.PythonExecutable != "/tmp/venv/bin/python" || cfg.CampusIngestion.PythonWorkerPath != "/tmp/parser.py" {
		t.Fatalf("campus ingestion config = %#v", cfg.CampusIngestion)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg.CampusIngestion.ChunkTargetSize = 99
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() error = nil for invalid chunk sizes")
	}
}

func TestDefaultSummaryConfigurationUsesDeterministicMode(t *testing.T) {
	cfg := Default()

	if cfg.Summary.Mode != "deterministic" ||
		cfg.Summary.PromptVersion != "session_summary_v1" ||
		cfg.Summary.Timeout.Value() != 10*time.Second ||
		!cfg.Summary.FallbackToDeterministic {
		t.Fatalf("Summary config = %#v", cfg.Summary)
	}
}

func TestLoadAppliesSummaryEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHOPS_SUMMARY_MODE", "llm")
	t.Setenv("WATCHOPS_SUMMARY_PROMPT_VERSION", "session_summary_v2")
	t.Setenv("WATCHOPS_SUMMARY_TIMEOUT", "750ms")
	t.Setenv("WATCHOPS_SUMMARY_FALLBACK_TO_DETERMINISTIC", "true")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Summary.Mode != "llm" ||
		cfg.Summary.PromptVersion != "session_summary_v2" ||
		cfg.Summary.Timeout.Value() != 750*time.Millisecond ||
		!cfg.Summary.FallbackToDeterministic {
		t.Fatalf("Summary config = %#v", cfg.Summary)
	}
}

func TestLoadAppliesElasticsearchEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WATCHOPS_ELASTICSEARCH_ENABLED", "true")
	t.Setenv("WATCHOPS_ELASTICSEARCH_ADDRESSES", "http://es-1:9200, http://es-2:9200")
	t.Setenv("WATCHOPS_ELASTICSEARCH_KNOWLEDGE_INDEX", "knowledge_test")
	t.Setenv("WATCHOPS_ELASTICSEARCH_REQUEST_TIMEOUT", "750ms")
	t.Setenv("WATCHOPS_KNOWLEDGE_CHUNK_MAX_SIZE", "640")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Elasticsearch.Enabled ||
		len(cfg.Elasticsearch.Addresses) != 2 ||
		cfg.Elasticsearch.KnowledgeIndex != "knowledge_test" ||
		cfg.Elasticsearch.RequestTimeout.Value() != 750*time.Millisecond {
		t.Fatalf("Elasticsearch config = %#v", cfg.Elasticsearch)
	}
	if cfg.Knowledge.ChunkMaxSize != 640 {
		t.Fatalf("Knowledge config = %#v", cfg.Knowledge)
	}
}

func TestDefaultKnowledgeRetrievalUsesBM25WithoutEmbeddings(t *testing.T) {
	cfg := Default()

	if cfg.Knowledge.RetrievalMode != "bm25" ||
		cfg.Knowledge.BM25TopK != 10 ||
		cfg.Knowledge.VectorTopK != 10 ||
		cfg.Knowledge.FinalTopK != 5 ||
		cfg.Knowledge.RRFK != 60 ||
		!cfg.Knowledge.FallbackToBM25 ||
		cfg.Embedding.Enabled ||
		cfg.Embedding.Dimension != 1024 ||
		cfg.Embedding.BaseURL != "https://api.siliconflow.cn/v1" ||
		cfg.Embedding.Model != "BAAI/bge-m3" ||
		cfg.Embedding.APIKeyEnv != "SILICONFLOW_API_KEY" ||
		!cfg.Rerank.Enabled ||
		cfg.Rerank.Provider != "rule" ||
		cfg.Rerank.APIKeyEnv != "SILICONFLOW_API_KEY" ||
		cfg.Rerank.CandidateK != 20 ||
		cfg.Rerank.TopK != 5 {
		t.Fatalf("Knowledge=%#v Embedding=%#v Rerank=%#v", cfg.Knowledge, cfg.Embedding, cfg.Rerank)
	}
}

func TestLoadAppliesKnowledgeAndEmbeddingEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATCHOPS_KNOWLEDGE_RETRIEVAL_MODE", "hybrid")
	t.Setenv("WATCHOPS_KNOWLEDGE_BM25_TOP_K", "12")
	t.Setenv("WATCHOPS_KNOWLEDGE_VECTOR_TOP_K", "14")
	t.Setenv("WATCHOPS_KNOWLEDGE_FINAL_TOP_K", "6")
	t.Setenv("WATCHOPS_KNOWLEDGE_RRF_K", "70")
	t.Setenv("WATCHOPS_KNOWLEDGE_FALLBACK_TO_BM25", "true")
	t.Setenv("WATCHOPS_EMBEDDING_ENABLED", "true")
	t.Setenv("WATCHOPS_EMBEDDING_BASE_URL", "http://embedding.test/v1")
	t.Setenv("WATCHOPS_EMBEDDING_MODEL", "embed-test")
	t.Setenv("WATCHOPS_EMBEDDING_DIMENSION", "8")
	t.Setenv("WATCHOPS_EMBEDDING_REQUEST_TIMEOUT", "750ms")
	t.Setenv("WATCHOPS_RERANK_ENABLED", "true")
	t.Setenv("WATCHOPS_RERANK_PROVIDER", "external")
	t.Setenv("WATCHOPS_RERANK_BASE_URL", "http://rerank.test/v1")
	t.Setenv("WATCHOPS_RERANK_MODEL", "rerank-test")
	t.Setenv("WATCHOPS_RERANK_TIMEOUT", "900ms")
	t.Setenv("WATCHOPS_RERANK_CANDIDATE_K", "18")
	t.Setenv("WATCHOPS_RERANK_TOP_K", "4")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Knowledge.RetrievalMode != "hybrid" ||
		cfg.Knowledge.BM25TopK != 12 ||
		cfg.Knowledge.VectorTopK != 14 ||
		cfg.Knowledge.FinalTopK != 6 ||
		cfg.Knowledge.RRFK != 70 ||
		!cfg.Embedding.Enabled ||
		cfg.Embedding.Model != "embed-test" ||
		cfg.Embedding.Dimension != 8 ||
		cfg.Embedding.RequestTimeout.Value() != 750*time.Millisecond ||
		!cfg.Rerank.Enabled ||
		cfg.Rerank.Provider != "external" ||
		cfg.Rerank.Model != "rerank-test" ||
		cfg.Rerank.Timeout.Value() != 900*time.Millisecond ||
		cfg.Rerank.CandidateK != 18 ||
		cfg.Rerank.TopK != 4 {
		t.Fatalf("Knowledge=%#v Embedding=%#v Rerank=%#v", cfg.Knowledge, cfg.Embedding, cfg.Rerank)
	}
}

func TestLoadAppliesMySQLEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WATCHOPS_MYSQL_ENABLED", "true")
	t.Setenv("WATCHOPS_MYSQL_DSN", "user:pass@tcp(mysql:3306)/watchops")
	t.Setenv("WATCHOPS_MYSQL_MAX_OPEN_CONNS", "20")
	t.Setenv("WATCHOPS_MYSQL_MAX_IDLE_CONNS", "8")
	t.Setenv("WATCHOPS_MYSQL_CONN_MAX_LIFETIME", "10m")
	t.Setenv("WATCHOPS_MYSQL_REQUEST_TIMEOUT", "900ms")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.MySQL.Enabled ||
		cfg.MySQL.MaxOpenConns != 20 ||
		cfg.MySQL.MaxIdleConns != 8 ||
		cfg.MySQL.ConnMaxLifetime.Value() != 10*time.Minute ||
		cfg.MySQL.RequestTimeout.Value() != 900*time.Millisecond {
		t.Fatalf("MySQL config = %#v", cfg.MySQL)
	}
}

func TestCampusAuthConfigurationIsFailClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WATCHOPS_MYSQL_ENABLED", "true")
	t.Setenv("WATCHOPS_AUTH_ENABLED", "true")
	if _, err := Load(path); err == nil {
		t.Fatal("Load() error = nil, want missing HMAC secret error")
	}

	t.Setenv("WATCHOPS_AUTH_HMAC_SECRET", "phase-2-test-secret-that-is-at-least-32-bytes")
	t.Setenv("WATCHOPS_AUTH_TOKEN_TTL", "2h")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Auth.Enabled || cfg.Auth.TokenTTL.Value() != 2*time.Hour {
		t.Fatalf("Auth config = %#v", cfg.Auth)
	}
}

func TestLoadAppliesTelemetryEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WATCHOPS_TELEMETRY_ENABLED", "true")
	t.Setenv("WATCHOPS_TELEMETRY_SERVICE_NAME", "watchops-lite")
	t.Setenv("WATCHOPS_TELEMETRY_ENVIRONMENT", "test")
	t.Setenv("WATCHOPS_TELEMETRY_OTLP_ENDPOINT", "collector:4317")
	t.Setenv("WATCHOPS_TELEMETRY_INSECURE", "false")
	t.Setenv("WATCHOPS_TELEMETRY_SAMPLE_RATIO", "0.5")
	t.Setenv("WATCHOPS_TELEMETRY_EXPORT_TIMEOUT", "750ms")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Telemetry.Enabled ||
		cfg.Telemetry.ServiceName != "watchops-lite" ||
		cfg.Telemetry.Environment != "test" ||
		cfg.Telemetry.OTLPEndpoint != "collector:4317" ||
		cfg.Telemetry.Insecure ||
		cfg.Telemetry.SampleRatio != 0.5 ||
		cfg.Telemetry.ExportTimeout.Value() != 750*time.Millisecond {
		t.Fatalf("Telemetry config = %#v", cfg.Telemetry)
	}
}

func TestDefaultTelemetryConfiguration(t *testing.T) {
	cfg := Default()

	if cfg.Telemetry.Enabled {
		t.Fatal("expected telemetry to be disabled by default")
	}
	if cfg.Telemetry.ServiceName != "agent" {
		t.Fatalf("Telemetry.ServiceName = %q, want agent", cfg.Telemetry.ServiceName)
	}
}

func TestLoadAppliesAgentAndLLMEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WATCHOPS_AGENT_MODE", "eino_react")
	t.Setenv("WATCHOPS_AGENT_MAX_ITERATIONS", "4")
	t.Setenv("WATCHOPS_AGENT_MAX_TOOL_CALLS", "9")
	t.Setenv("WATCHOPS_AGENT_MAX_CONSECUTIVE_TOOL_FAILURES", "2")
	t.Setenv("WATCHOPS_AGENT_TIMEOUT", "12s")
	t.Setenv("WATCHOPS_AGENT_TOTAL_EXECUTION_TIMEOUT", "14s")
	t.Setenv("WATCHOPS_AGENT_ENABLE_JSON_REPAIR_ONCE", "false")
	t.Setenv("WATCHOPS_AGENT_ENABLE_REPEATED_TOOL_DETECTION", "false")
	t.Setenv("WATCHOPS_AGENT_PROMPT_VERSION", "watchops_agent_v1")
	t.Setenv("WATCHOPS_LLM_ENABLED", "true")
	t.Setenv("WATCHOPS_LLM_BASE_URL", "http://model.local/v1")
	t.Setenv("WATCHOPS_LLM_MODEL", "test-model")
	t.Setenv("WATCHOPS_LLM_TEMPERATURE", "0.4")
	t.Setenv("WATCHOPS_LLM_MAX_TOKENS", "512")
	t.Setenv("WATCHOPS_LLM_REQUEST_TIMEOUT", "8s")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Agent.Mode != "eino_react" ||
		cfg.Agent.MaxIterations != 4 ||
		cfg.Agent.MaxToolCalls != 9 ||
		cfg.Agent.MaxConsecutiveToolFailures != 2 ||
		cfg.Agent.Timeout.Value() != 12*time.Second ||
		cfg.Agent.TotalExecutionTimeout.Value() != 14*time.Second ||
		cfg.Agent.EnableJSONRepairOnce ||
		cfg.Agent.EnableRepeatedToolDetection ||
		!cfg.LLM.Enabled ||
		cfg.LLM.Model != "test-model" ||
		cfg.LLM.Temperature != 0.4 ||
		cfg.LLM.MaxTokens != 512 ||
		cfg.LLM.RequestTimeout.Value() != 8*time.Second {
		t.Fatalf("Agent=%#v LLM=%#v", cfg.Agent, cfg.LLM)
	}
}
