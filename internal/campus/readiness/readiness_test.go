package readiness

import (
	"context"
	"errors"
	"testing"
	"time"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

type testProbe struct {
	name string
	err  error
}

func TestRealEmbeddingGateRequiresMatchingControlledEvidence(t *testing.T) {
	cfg := config.Default()
	cfg.Embedding.Enabled = true
	cfg.Embedding.BaseURL, cfg.Embedding.Model, cfg.Embedding.APIKeyEnv = "https://api.siliconflow.cn/v1", "BAAI/bge-m3", "SILICONFLOW_API_KEY"
	cfg.Embedding.Dimension = 1024
	cfg.CampusPublishing.IndexName = "monashmate-campus-chunks-v3-test"
	metric := EmbeddingGateMetric{RecallAt5: 1, MRR: .9}
	evidence := &EmbeddingGateEvidence{State: GatePass, Provider: "openai_compatible", Model: "BAAI/bge-m3",
		Dimension: 1024, Index: cfg.CampusPublishing.IndexName, InputVersion: publishing.EmbeddingInputVersionV1,
		RealProvider: true, ProviderCalls: 4, DocumentCount: 7, VersionCount: 7, ChunkCount: 34,
		EvaluationCases: 10, CompletedAt: time.Now().UTC(), RetrievalMetrics: map[string]EmbeddingGateMetric{
			"bm25": metric, "dense": metric, "hybrid_pre_rerank": metric, "hybrid_rerank": metric,
		}}
	results := AssessRealModelGatesWithEvidence(cfg, func(name string) string {
		if name == "SILICONFLOW_API_KEY" {
			return "available"
		}
		return ""
	}, evidence)
	if results[0].State != GatePass {
		t.Fatalf("embedding gate = %#v", results[0])
	}
	evidence.Dimension = 1536
	results = AssessRealModelGatesWithEvidence(cfg, func(string) string { return "available" }, evidence)
	if results[0].State != GateBlocked {
		t.Fatalf("mismatched embedding gate = %#v", results[0])
	}
}

func (p testProbe) Name() string                { return p.name }
func (p testProbe) Check(context.Context) error { return p.err }

func TestRealModelGatesFailClosedWithoutCredentials(t *testing.T) {
	cfg := config.Default()
	cfg.Embedding.Enabled = true
	cfg.Embedding.BaseURL, cfg.Embedding.Model, cfg.Embedding.APIKeyEnv = "https://provider.test/v1", "embed", "EMBED_KEY"
	cfg.Rerank.Enabled = true
	cfg.Rerank.Provider, cfg.Rerank.BaseURL, cfg.Rerank.Model, cfg.Rerank.APIKeyEnv = "external", "https://provider.test/v1", "rerank", "RERANK_KEY"
	cfg.LLM.Enabled = true
	cfg.LLM.BaseURL, cfg.LLM.Model, cfg.LLM.APIKeyEnv = "https://provider.test/v1", "chat", "LLM_KEY"
	results := AssessRealModelGates(cfg, func(string) string { return "" })
	for _, result := range results {
		if result.State != GateBlocked || result.Reason == "" {
			t.Fatalf("gate did not fail closed: %#v", result)
		}
	}
}

func TestReadinessSeparatesDependencyFailures(t *testing.T) {
	cfg := config.Default()
	validator := New(cfg, graph.DefaultStrategyVersions(), testProbe{name: "mysql_ping", err: errors.New("unavailable")})
	validator.getenv = func(string) string { return "" }
	report := validator.Check(context.Background())
	if report.Ready {
		t.Fatal("incomplete production configuration reported ready")
	}
	found := false
	for _, check := range report.Checks {
		if check.Name == "mysql_ping" && !check.Ready {
			found = true
		}
	}
	if !found || len(report.Gates) != 4 {
		t.Fatalf("report=%#v", report)
	}
}

func TestReadinessDistinguishesLegacyFromCampusCapability(t *testing.T) {
	cfg := config.Default()
	validator := New(cfg, graph.DefaultStrategyVersions(),
		testProbe{name: "redis_ping"}, testProbe{name: "mysql_ping", err: errors.New("unavailable")})
	validator.getenv = func(string) string { return "" }
	report := validator.Check(context.Background())
	if !report.LegacyReady || report.CampusReady || report.Ready || report.ServingMode != "legacy" || !report.KillSwitch {
		t.Fatalf("report=%#v", report)
	}
}
