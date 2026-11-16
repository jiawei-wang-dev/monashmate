package bootstrap

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	llmprovider "github.com/jiawei-wang-dev/WatchOps-Lite/internal/llm"
	es "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	"github.com/redis/go-redis/v9"
)

type EvaluationRuntime struct {
	Graph              *graph.Runtime
	Baseline, External *retrieval.Service
	Snapshot           func() llmprovider.Snapshot
	Operations         func() map[string]llmprovider.Snapshot
}

// NewEvaluationRuntime reuses the actual Campus composition. Per-run caches
// keep the comparison's candidates and real query vectors identical.
func NewEvaluationRuntime(ctx context.Context, cfg config.Config, db *sql.DB, redisClient *redis.Client, index *es.Client) (EvaluationRuntime, error) {
	if !cfg.Embedding.Enabled || cfg.Embedding.Provider != "openai_compatible" || !cfg.LLM.Enabled || !cfg.Rerank.Enabled || cfg.Rerank.Provider != "external" {
		return EvaluationRuntime{}, fmt.Errorf("real Campus providers must be enabled")
	}
	provider := buildEmbeddingProvider(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if provider == nil {
		return EvaluationRuntime{}, fmt.Errorf("real embedding provider unavailable")
	}
	memo := &evaluationEmbeddings{provider: provider, values: map[string][]float32{}}
	store, err := fact.NewMySQLStore(db)
	if err != nil {
		return EvaluationRuntime{}, err
	}
	facts, err := fact.NewService(store)
	if err != nil {
		return EvaluationRuntime{}, err
	}
	learningStore, err := learning.NewMySQLStore(db)
	if err != nil {
		return EvaluationRuntime{}, err
	}
	service, err := learning.NewService(learningStore, nil)
	if err != nil {
		return EvaluationRuntime{}, err
	}
	components, err := buildCampusRuntime(ctx, cfg, db, redisClient, index, facts, service, memo)
	if err != nil {
		return EvaluationRuntime{}, err
	}
	source, err := retrieval.NewElasticsearchStore(index, cfg.CampusPublishing.IndexName, cfg.Embedding.Model, cfg.Embedding.Dimension)
	if err != nil {
		return EvaluationRuntime{}, err
	}
	candidates := &evaluationCandidates{source: source, values: map[string][]retrieval.SearchCandidate{}}
	baselineCfg := cfg
	baselineCfg.Rerank.Enabled = false
	baseline, err := buildCampusRetriever(baselineCfg, candidates, facts, memo)
	if err != nil {
		return EvaluationRuntime{}, err
	}
	external, err := buildCampusRetriever(cfg, candidates, facts, memo)
	if err != nil {
		return EvaluationRuntime{}, err
	}
	return EvaluationRuntime{Graph: components.Runtime, Baseline: baseline, External: external, Snapshot: components.ModelSnapshot, Operations: components.GlobalStats}, nil
}
