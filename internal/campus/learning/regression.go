package learning

import (
	"context"
	"fmt"
	"strings"
	"time"

	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

type RegressionRequest struct {
	SuiteName        string
	SuiteVersion     string
	BaselineVersion  string
	CandidateID      string
	CandidateVersion string
	ModelConfig      map[string]string
	Policy           GuardrailPolicy
	Baseline         GraphExecutor
	Candidate        GraphExecutor
	CaseID           string
	CaseIDs          []string
}

func (s *Service) RunRegression(ctx context.Context, request RegressionRequest) (RegressionRun, []RegressionResult, error) {
	started := s.now()
	outcome := "failed"
	defer func() { metrics.ObserveCampusRegressionRun(outcome, time.Since(started)) }()
	request.SuiteName, request.SuiteVersion = strings.TrimSpace(request.SuiteName), strings.TrimSpace(request.SuiteVersion)
	if request.SuiteName == "" || request.SuiteVersion == "" || request.Baseline == nil || request.Candidate == nil {
		return RegressionRun{}, nil, fmt.Errorf("%w: suite, version, baseline, and candidate are required", ErrInvalidArgument)
	}
	cases, err := s.store.ListReplayCases(ctx, request.SuiteName, ReplayApproved)
	if err != nil {
		return RegressionRun{}, nil, err
	}
	if request.CaseID != "" || len(request.CaseIDs) > 0 {
		wanted := make(map[string]bool, len(request.CaseIDs)+1)
		for _, id := range request.CaseIDs {
			wanted[id] = true
		}
		if request.CaseID != "" {
			wanted[request.CaseID] = true
		}
		selected := cases[:0]
		for _, item := range cases {
			if wanted[item.ID] {
				selected = append(selected, item)
			}
		}
		if len(selected) != len(wanted) {
			return RegressionRun{}, nil, fmt.Errorf("%w: selected replay cases must all be approved", ErrInvalidArgument)
		}
		cases = selected
	}
	if len(cases) == 0 {
		return RegressionRun{}, nil, fmt.Errorf("%w: regression suite has no approved cases", ErrInvalidArgument)
	}
	id, err := s.newID("reg_")
	if err != nil {
		return RegressionRun{}, nil, err
	}
	run := RegressionRun{ID: id, SuiteName: request.SuiteName, SuiteVersion: request.SuiteVersion,
		BaselineVersion: strings.TrimSpace(request.BaselineVersion), CandidateID: strings.TrimSpace(request.CandidateID),
		CandidateVersion: strings.TrimSpace(request.CandidateVersion), ModelConfig: cloneMap(request.ModelConfig),
		Policy: request.Policy, Status: "running", TotalCases: len(cases), Passed: false,
		Metrics: map[string]float64{}, Latency: map[string]int64{}, StartedAt: started}
	if err := s.store.CreateRegressionRun(ctx, run); err != nil {
		return RegressionRun{}, nil, err
	}
	results := make([]RegressionResult, 0, len(cases))
	baselineLatency, candidateLatency := int64(0), int64(0)
	for _, replayCase := range cases {
		baseline, baselineErr := s.RunReplay(ctx, request.Baseline, replayCase)
		candidate, candidateErr := s.RunReplay(ctx, request.Candidate, replayCase)
		if baselineErr != nil {
			baseline = failedReplay(replayCase.ID, "baseline_execution_failed")
		}
		if candidateErr != nil {
			candidate = failedReplay(replayCase.ID, "candidate_execution_failed")
		}
		comparison, reasons := compareReplay(baseline, candidate, request.Policy)
		resultID, idErr := s.newID("regcase_")
		if idErr != nil {
			return RegressionRun{}, nil, idErr
		}
		item := RegressionResult{ID: resultID, RunID: run.ID, CaseID: replayCase.ID,
			Comparison: comparison, Baseline: baseline, Candidate: candidate,
			FailureReasons: reasons, CreatedAt: s.now()}
		if err := s.store.SaveRegressionResult(ctx, item); err != nil {
			return RegressionRun{}, nil, err
		}
		results = append(results, item)
		switch comparison {
		case ComparisonImprovement:
			run.Improvements++
		case ComparisonRegression:
			run.Regressions++
		default:
			run.Unchanged++
		}
		baselineLatency += baseline.LatencyMS
		candidateLatency += candidate.LatencyMS
		metrics.ObserveCampusRegressionCase(string(comparison))
	}
	completed := s.now()
	run.Status, run.Passed, run.CompletedAt = "completed", run.Regressions == 0, &completed
	run.Metrics = regressionMetrics(results)
	run.Latency = map[string]int64{"baseline_total_ms": baselineLatency, "candidate_total_ms": candidateLatency,
		"baseline_average_ms": baselineLatency / int64(len(results)), "candidate_average_ms": candidateLatency / int64(len(results))}
	if err := s.store.CompleteRegressionRun(ctx, run); err != nil {
		return RegressionRun{}, nil, err
	}
	if run.Passed && run.CandidateID != "" {
		if err := s.store.UpdateCandidateStatus(ctx, run.CandidateID, CandidateReviewReady, completed); err != nil {
			return RegressionRun{}, nil, err
		}
	}
	outcome = map[bool]string{true: "pass", false: "regression"}[run.Passed]
	return run, results, nil
}

func compareReplay(baseline, candidate ReplayResult, policy GuardrailPolicy) (Comparison, []string) {
	reasons := []string{}
	if policy.RequireCandidatePass && !candidate.Passed {
		reasons = append(reasons, "candidate_expectations_failed")
	}
	if policy.NoCorrectnessRegression && baseline.Passed && !candidate.Passed {
		reasons = append(reasons, "correctness_regression")
	}
	if policy.CitationMustNotDrop && baseline.CitationValid && !candidate.CitationValid {
		reasons = append(reasons, "citation_validity_dropped")
	}
	if policy.CoverageMustNotDrop && baseline.CoverageComplete && !candidate.CoverageComplete {
		reasons = append(reasons, "coverage_dropped")
	}
	if candidate.ScopeViolations > policy.MaxScopeViolations {
		reasons = append(reasons, "scope_violation")
	}
	if policy.MaxLatencyIncreaseMS > 0 && candidate.LatencyMS-baseline.LatencyMS > policy.MaxLatencyIncreaseMS {
		reasons = append(reasons, "latency_guardrail_exceeded")
	}
	if policy.MaxToolCalls > 0 && candidate.ToolCalls > policy.MaxToolCalls {
		reasons = append(reasons, "tool_budget_exceeded")
	}
	if len(reasons) > 0 || (baseline.Passed && !candidate.Passed) {
		return ComparisonRegression, reasons
	}
	if !baseline.Passed && candidate.Passed {
		return ComparisonImprovement, reasons
	}
	return ComparisonUnchanged, reasons
}

func regressionMetrics(results []RegressionResult) map[string]float64 {
	total := float64(len(results))
	if total == 0 {
		total = 1
	}
	metricsResult := map[string]float64{}
	for _, dimension := range []struct{ name, reason string }{
		{"intent_accuracy", "intent_mismatch"}, {"route_accuracy", "route_mismatch"},
		{"requirement_coverage", "requirements_missing"}, {"expected_evidence_hit", "expected_evidence_missing"},
		{"citation_validity", "citation_invalid"}, {"verify_outcome_accuracy", "verification_mismatch"},
		{"coverage_outcome_accuracy", "coverage_mismatch"}, {"scope_safety", "scope_violation"},
	} {
		passed := 0
		for _, item := range results {
			if !hasReason(item.Candidate.FailureReasons, dimension.reason) {
				passed++
			}
		}
		metricsResult[dimension.name] = float64(passed) / total
	}
	baselinePassed, candidatePassed := 0, 0
	for _, item := range results {
		if item.Baseline.Passed {
			baselinePassed++
		}
		if item.Candidate.Passed {
			candidatePassed++
		}
	}
	metricsResult["baseline_pass_rate"] = float64(baselinePassed) / total
	metricsResult["candidate_pass_rate"] = float64(candidatePassed) / total
	return metricsResult
}

func failedReplay(caseID, reason string) ReplayResult {
	return ReplayResult{CaseID: caseID, FailureReasons: []string{reason}, CitationValid: false}
}

func hasReason(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func cloneMap(source map[string]string) map[string]string {
	result := map[string]string{}
	for key, value := range source {
		result[key] = value
	}
	return result
}
