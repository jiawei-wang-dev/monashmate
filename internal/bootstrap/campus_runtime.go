package bootstrap

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"

	campuscontext "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/context"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	campusgraph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/provider"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	llmprovider "github.com/jiawei-wang-dev/WatchOps-Lite/internal/llm"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/redis/go-redis/v9"
)

// buildCampusRuntime composes the production Campus graph from the same fact,
// retrieval, memory and provider implementations exercised by the migration
// gates. It deliberately does not install a mock model or deterministic
// embedding fallback.
type campusRuntimeComponents struct {
	Runtime       *campusgraph.Runtime
	Memory        *memory.Service
	ModelSnapshot func() llmprovider.Snapshot
	GlobalStats   func() map[string]llmprovider.Snapshot
}

func buildCampusRuntime(
	ctx context.Context,
	cfg config.Config,
	db *sql.DB,
	redisClient *redis.Client,
	esClient *elasticsearchplatform.Client,
	facts *fact.Service,
	learningService *learning.Service,
	embedder embedding.Provider,
) (campusRuntimeComponents, error) {
	if db == nil || redisClient == nil || esClient == nil || facts == nil || learningService == nil || embedder == nil {
		return campusRuntimeComponents{}, fmt.Errorf("campus graph dependencies are incomplete")
	}
	configs, err := department.DefaultModelConfigRegistry()
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	tools, err := department.NewToolRegistry(nil)
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	evidenceProcessor, err := evidence.NewProcessor(facts, evidence.ScoringPolicy{})
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	contextAssembler, err := campuscontext.NewAssembler(campuscontext.Config{
		MaxCharacters: cfg.CampusMemory.ContextMaxCharacters, SingleItemMaxRunes: cfg.CampusMemory.SingleMemoryItemMaxRunes,
	})
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	searchStore, err := retrieval.NewElasticsearchStore(esClient, cfg.CampusPublishing.IndexName,
		cfg.Embedding.Model, cfg.Embedding.Dimension)
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	retriever, err := buildCampusRetriever(cfg, searchStore, facts, embedder)
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	chatModel, err := provider.NewOpenAICompatible(ctx, cfg.LLM, strings.TrimSpace(os.Getenv(cfg.LLM.APIKeyEnv)))
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	models, err := provider.NewGlobalModels(chatModel)
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	var refundReader department.RefundStatusReader = department.MySQLRefundStatusReader{DB: db}
	if path := strings.TrimSpace(os.Getenv("WATCHOPS_CAMPUS_REFUND_DEMO_FILE")); path != "" {
		refundReader, err = department.LoadDemoRefundReader(path)
		if err != nil {
			return campusRuntimeComponents{}, err
		}
	}
	runner, err := department.NewRunner(configs, tools, retriever, evidenceProcessor, contextAssembler, chatModel, refundReader)
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	fanout, err := department.NewFanout(runner, department.FanoutConfig{MaxConcurrentDepartments: 2, GlobalTimeout: 30 * time.Second})
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	sessionStore, err := session.NewRedisStore(redisClient, cfg.CampusMemory.SessionFocusTTL.Value())
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	sessions, err := session.NewService(sessionStore)
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	memoryStore, err := memory.NewMySQLStore(db)
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	memories, err := memory.NewService(memoryStore, facts, memory.Limits{
		Episodic: cfg.CampusMemory.MaxEpisodicCandidates, User: cfg.CampusMemory.MaxUserMemoryCandidates,
		Organization: cfg.CampusMemory.MaxOrganizationCandidates, MaxItemRunes: cfg.CampusMemory.SingleMemoryItemMaxRunes,
	})
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	runtime, err := campusgraph.NewRuntime(ctx, models, models, models, models, sessions, memories, fanout,
		contextAssembler, configs, nil, campusgraph.Config{
			// The graph performs bounded intent and synthesis calls. Its deadline
			// must exceed the configured single-provider timeout so a successful
			// response is not cancelled by the composition root first.
			Timeout:                      cfg.LLM.RequestTimeout.Value() + 30*time.Second,
			PreferCorroboratedTopicRoute: true,
			RetryBudget:                  campusgraph.GlobalRetryBudget{MaxSynthesisRetries: 1, MaxDepartmentRetries: 1},
			VerificationPolicy:           campusgraph.VerificationPolicy{HITLOnConflict: true, HITLOnHighRiskMissing: true, HITLOnSemanticUncertain: true},
			MemoryLimits: memory.Query{EpisodicLimit: cfg.CampusMemory.MaxEpisodicCandidates,
				UserLimit: cfg.CampusMemory.MaxUserMemoryCandidates, OrganizationLimit: cfg.CampusMemory.MaxOrganizationCandidates},
			BusinessTrace: learningService, StrategyVersions: campusgraph.DefaultStrategyVersions(), TraceRetention: 30 * 24 * time.Hour,
		})
	if err != nil {
		return campusRuntimeComponents{}, err
	}
	snapshotter, ok := chatModel.(interface{ Snapshot() llmprovider.Snapshot })
	if !ok {
		return campusRuntimeComponents{}, fmt.Errorf("Campus provider usage statistics unavailable")
	}
	return campusRuntimeComponents{Runtime: runtime, Memory: memories, ModelSnapshot: snapshotter.Snapshot, GlobalStats: models.OperationStats}, nil
}
