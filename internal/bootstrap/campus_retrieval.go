package bootstrap

import (
	"fmt"
	"os"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
)

// Campus keeps its frozen RRF order unless an external reranker is enabled.
// The legacy rule provider continues to serve WatchOps knowledge retrieval.
func buildCampusRetriever(cfg config.Config, store retrieval.CandidateStore, facts retrieval.FactValidator, embedder embedding.Provider) (*retrieval.Service, error) {
	var ranker rerank.Reranker
	if cfg.Rerank.Enabled && strings.EqualFold(cfg.Rerank.Provider, "external") {
		external, err := rerank.NewExternal(rerank.ExternalConfig{BaseURL: cfg.Rerank.BaseURL, APIKey: os.Getenv(cfg.Rerank.APIKeyEnv), Model: cfg.Rerank.Model, Timeout: cfg.Rerank.Timeout.Value()})
		if err != nil {
			return nil, fmt.Errorf("configure Campus external reranker: %w", err)
		}
		ranker, err = rerank.NewComposite(external, rerank.NewPreserveOrder())
		if err != nil {
			return nil, err
		}
	}
	return retrieval.NewService(store, facts, embedder, ranker, retrieval.Config{
		Mode:     retrieval.Mode(strings.ToLower(strings.TrimSpace(cfg.CampusRetrieval.Mode))),
		BM25TopK: cfg.CampusRetrieval.BM25TopK, DenseTopK: cfg.CampusRetrieval.DenseTopK,
		FusionTopK: cfg.CampusRetrieval.FusionTopK, RerankTopK: cfg.CampusRetrieval.RerankTopK,
		FinalTopN: cfg.CampusRetrieval.FinalTopN, RRFK: cfg.CampusRetrieval.RRFK,
		EmbeddingModel: cfg.Embedding.Model, EmbeddingDimension: cfg.Embedding.Dimension,
	})
}
