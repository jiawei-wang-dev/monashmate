package learning

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

func TestRegressionRequiresCandidateExpectationsWhenConfigured(t *testing.T) {
	comparison, reasons := compareReplay(ReplayResult{}, ReplayResult{}, GuardrailPolicy{RequireCandidatePass: true})
	if comparison != ComparisonRegression || !hasReason(reasons, "candidate_expectations_failed") {
		t.Fatalf("two failing results must not pass the workbench gate: %s %v", comparison, reasons)
	}
}

func TestRegressionPersistsImprovementRegressionAndGuardrails(t *testing.T) {
	service, store := newTestService(t)
	now := time.Now().UTC()
	store.candidates["candidate-1"] = StrategyCandidate{ID: "candidate-1", Status: CandidatePending}
	for _, id := range []string{"case-1", "case-2", "case-3"} {
		store.replays[id] = ReplayCase{ID: id, SuiteName: "campus-core-v1", Status: ReplayApproved, Policy: ReplayCurrentPolicy, Query: "q", Principal: testPrincipal("replay"), AsOf: now, Expectations: ReplayExpectations{Outcome: graph.OutcomeAnswered}}
	}
	baseline := graphExecutorFunc(func(_ context.Context, request graph.Request) (graph.CampusFinalResult, error) {
		if strings.HasSuffix(request.RequestID, "case-2") {
			return graph.CampusFinalResult{Outcome: graph.OutcomeFallback}, nil
		}
		return replayOutput(graph.OutcomeAnswered, graph.VerificationPass, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "EV-1", true), nil
	})
	candidate := graphExecutorFunc(func(_ context.Context, request graph.Request) (graph.CampusFinalResult, error) {
		if strings.HasSuffix(request.RequestID, "case-3") {
			return graph.CampusFinalResult{Outcome: graph.OutcomeFallback}, nil
		}
		return replayOutput(graph.OutcomeAnswered, graph.VerificationPass, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "EV-1", true), nil
	})
	run, results, err := service.RunRegression(context.Background(), RegressionRequest{SuiteName: "campus-core-v1", SuiteVersion: "v1", BaselineVersion: "base", CandidateID: "candidate-1", CandidateVersion: "candidate",
		Policy: GuardrailPolicy{NoCorrectnessRegression: true, CitationMustNotDrop: true, CoverageMustNotDrop: true, MaxScopeViolations: 0, MaxToolCalls: 3}, Baseline: baseline, Candidate: candidate})
	if err != nil {
		t.Fatal(err)
	}
	if run.Passed || run.Improvements != 1 || run.Regressions != 1 || run.Unchanged != 1 || len(results) != 3 {
		t.Fatalf("run/results = %#v / %#v", run, results)
	}
	seen := map[Comparison]int{}
	for _, item := range results {
		seen[item.Comparison]++
	}
	if seen[ComparisonImprovement] != 1 || seen[ComparisonRegression] != 1 || seen[ComparisonUnchanged] != 1 {
		t.Fatalf("comparisons = %#v", seen)
	}
	persisted, persistedResults, err := store.GetRegressionRun(context.Background(), run.ID)
	if err != nil || persisted.Status != "completed" || len(persistedResults) != 3 {
		t.Fatalf("persisted = %#v / %d / %v", persisted, len(persistedResults), err)
	}
	if store.candidates["candidate-1"].Status != CandidatePending {
		t.Fatal("regressing candidate status changed")
	}
}

func TestRegressionMarksPassingCandidateReviewReadyButNeverActive(t *testing.T) {
	service, store := newTestService(t)
	now := time.Now().UTC()
	store.candidates["candidate-2"] = StrategyCandidate{ID: "candidate-2", Status: CandidatePending}
	store.replays["stable"] = ReplayCase{ID: "stable", SuiteName: "suite", Status: ReplayApproved, Policy: ReplayCurrentPolicy, Query: "q", Principal: testPrincipal("u"), AsOf: now, Expectations: ReplayExpectations{Outcome: graph.OutcomeAnswered}}
	executor := graphExecutorFunc(func(context.Context, graph.Request) (graph.CampusFinalResult, error) {
		return replayOutput(graph.OutcomeAnswered, graph.VerificationPass, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "EV-1", true), nil
	})
	run, _, err := service.RunRegression(context.Background(), RegressionRequest{SuiteName: "suite", SuiteVersion: "v1", CandidateID: "candidate-2", CandidateVersion: "v2", Baseline: executor, Candidate: executor, Policy: GuardrailPolicy{NoCorrectnessRegression: true, CitationMustNotDrop: true, CoverageMustNotDrop: true}})
	if err != nil || !run.Passed {
		t.Fatalf("run/error = %#v / %v", run, err)
	}
	if store.candidates["candidate-2"].Status != CandidateReviewReady {
		t.Fatalf("candidate = %#v", store.candidates["candidate-2"])
	}
}
