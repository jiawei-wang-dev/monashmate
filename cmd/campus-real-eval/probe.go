package main

import (
	"context"
	"fmt"
	"os"
	"time"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/provider"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

// probeIntent selects a candidate, never qualifies a model gate. It uses the
// actual structured provider adapter and three unchanged reviewed queries.
func probeIntent(cfg config.Config, cases []learning.ReplayCase, path, budgetURL string) error {
	model, err := provider.NewOpenAICompatible(context.Background(), cfg.LLM, os.Getenv(cfg.LLM.APIKeyEnv))
	if err != nil {
		return err
	}
	models, err := provider.NewGlobalModels(model)
	if err != nil {
		return err
	}
	type result struct {
		ID        string
		Proposal  graph.IntentProposal
		LatencyMS int64
		Passed    bool
		Error     string `json:"error,omitempty"`
	}
	results := []result{}
	for _, item := range cases {
		expected := graph.IntentKnowledgeQuery
		switch item.ID {
		case "release-v2-transcript":
		case "release-v2-cross-department":
			expected = graph.IntentMultiDepartmentQuery
		case "release-v2-clarification":
			expected = graph.IntentFallback
		default:
			continue
		}
		if err := budgetReady(budgetURL); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		started := time.Now()
		proposal, err := models.Recognize(ctx, graph.IntentModelInput{Query: item.Query, Structured: item.StructuredInput})
		cancel()
		value := result{ID: item.ID, Proposal: proposal, LatencyMS: time.Since(started).Milliseconds(), Passed: err == nil && proposal.Type == expected}
		if err != nil {
			value.Error = "provider_or_contract_failure"
			if ctx.Err() != nil {
				value.Error = "node_deadline_exceeded"
			}
		}
		results = append(results, value)
	}
	if err := writeJSON(path, map[string]any{"model": cfg.LLM.Model, "kind": "candidate_selection_only", "results": results}); err != nil {
		return err
	}
	for _, v := range results {
		if !v.Passed {
			return fmt.Errorf("intent probe did not meet existing node deadline or structured contract")
		}
	}
	return nil
}
