package readiness

import (
	"context"
	"errors"
	"testing"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

type testProbe struct {
	name string
	err  error
}

func (p testProbe) Name() string                { return p.name }
func (p testProbe) Check(context.Context) error { return p.err }

func TestRealModelGatesFailClosedWithoutCredentials(t *testing.T) {
	cfg := config.Default()
	cfg.Embedding.Enabled = true
	cfg.Embedding.BaseURL, cfg.Embedding.Model, cfg.Embedding.APIKeyEnv = "https://provider.test/v1", "embed", "EMBED_KEY"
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
