package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/bootstrap"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

// inspectCrossDepartment records the ranking-to-coverage boundary. It never
// emits gate evidence, changes fixtures or invokes an LLM.
func inspectCrossDepartment(ctx context.Context, runtime bootstrap.EvaluationRuntime, db *sql.DB, cases []learning.ReplayCase, path, budgetURL string) error {
	store, err := fact.NewMySQLStore(db)
	if err != nil {
		return err
	}
	facts, err := fact.NewService(store)
	if err != nil {
		return err
	}
	processor, err := evidence.NewProcessor(facts, evidence.ScoringPolicy{})
	if err != nil {
		return err
	}
	reports := map[fact.DepartmentID]any{}
	for _, item := range cases {
		if item.ID != "release-v2-cross-department" {
			continue
		}
		for _, id := range item.Expectations.Departments {
			if err := budgetReady(budgetURL); err != nil {
				return err
			}
			response, err := runtime.External.Retrieve(ctx, retrieval.Request{Query: item.Query, AllowedDepartments: []fact.DepartmentID{id}, AsOf: time.Now().UTC()})
			if err != nil {
				return err
			}
			if response.Stats.RerankFallback != "" {
				return fmt.Errorf("external reranker diagnostic unavailable")
			}
			requirement := evidence.CoverageRequirement{Key: "answer_" + string(id), DepartmentID: id, Required: true}
			report, err := processor.Process(ctx, evidence.ProcessRequest{Evidence: evidence.FromRetrieval(response.Results, requirement.Key), AllowedDepartments: []fact.DepartmentID{id}, Requirements: []evidence.CoverageRequirement{requirement}, AsOf: time.Now().UTC()})
			if err != nil {
				return err
			}
			reports[id] = map[string]any{"retrieval": response, "governed": report}
		}
	}
	if len(reports) == 0 {
		return fmt.Errorf("reviewed diagnostic case missing")
	}
	return writeJSON(path, map[string]any{"kind": "diagnostic_only", "departments": reports})
}
