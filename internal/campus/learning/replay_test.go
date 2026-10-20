package learning

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

type graphExecutorFunc func(context.Context, graph.Request) (graph.CampusFinalResult, error)

func (f graphExecutorFunc) Run(ctx context.Context, request graph.Request) (graph.CampusFinalResult, error) {
	return f(ctx, request)
}

func TestReplayScenariosAndDeterministicStability(t *testing.T) {
	service, _ := newTestService(t)
	complete, incomplete := true, false
	principal := testPrincipal("replay-user")
	principal.DepartmentScope = auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC})
	tests := []struct {
		name      string
		caseValue ReplayCase
		output    graph.CampusFinalResult
		pass      bool
		reason    string
	}{
		{name: "single", caseValue: replayCase("single", principal, ReplayExpectations{Intent: graph.IntentKnowledgeQuery, Departments: []fact.DepartmentID{fact.DepartmentJWC}, Outcome: graph.OutcomeAnswered, Verification: graph.VerificationPass, CoverageComplete: &complete}), output: replayOutput(graph.OutcomeAnswered, graph.VerificationPass, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "EV-1", true), pass: true},
		{name: "multi", caseValue: replayCase("multi", principal, ReplayExpectations{Departments: []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC}, Outcome: graph.OutcomeAnswered}), output: multiOutput(), pass: true},
		{name: "clarification", caseValue: replayCase("clarify", principal, ReplayExpectations{Outcome: graph.OutcomeClarification}), output: replayOutput(graph.OutcomeClarification, graph.VerificationLimited, nil, "", "", false), pass: true},
		{name: "coverage_incomplete", caseValue: replayCase("limited", principal, ReplayExpectations{Outcome: graph.OutcomeLimited, Verification: graph.VerificationLimited, CoverageComplete: &incomplete}), output: replayOutput(graph.OutcomeLimited, graph.VerificationLimited, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "", false), pass: true},
		{name: "wrong_scope", caseValue: replayCase("scope", principal, ReplayExpectations{}), output: replayOutput(graph.OutcomeAnswered, graph.VerificationPass, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentHQAQ, "EV-outside", true), pass: false, reason: "scope_violation"},
		{name: "archived_stale_evidence", caseValue: replayCase("stale", principal, ReplayExpectations{EvidenceIDs: []evidence.EvidenceID{"EV-archived"}}), output: replayOutput(graph.OutcomeLimited, graph.VerificationLimited, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "", false), pass: false, reason: "expected_evidence_missing"},
		{name: "citation_hallucination", caseValue: replayCase("citation", principal, ReplayExpectations{}), output: replayOutput(graph.OutcomeAnswered, graph.VerificationPass, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "", true), pass: false, reason: "citation_invalid"},
		{name: "partial_department", caseValue: replayCase("partial", principal, ReplayExpectations{Outcome: graph.OutcomeLimited}), output: replayOutput(graph.OutcomeLimited, graph.VerificationLimited, []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC}, fact.DepartmentJWC, "EV-1", false), pass: true},
		{name: "retry", caseValue: replayCase("retry", principal, ReplayExpectations{Outcome: graph.OutcomeAnswered}), output: withRetry(replayOutput(graph.OutcomeAnswered, graph.VerificationPass, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "EV-1", true)), pass: true},
		{name: "hitl", caseValue: replayCase("hitl", principal, ReplayExpectations{Outcome: graph.OutcomeHITL, Verification: graph.VerificationHITL}), output: replayOutput(graph.OutcomeHITL, graph.VerificationHITL, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "", false), pass: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			executor := graphExecutorFunc(func(_ context.Context, request graph.Request) (graph.CampusFinalResult, error) {
				if request.ExecutionMode != graph.ExecutionModeReplay || request.AsOf != test.caseValue.AsOf || request.Principal.UserID != test.caseValue.Principal.UserID {
					t.Fatalf("unsafe replay request = %#v", request)
				}
				return test.output, nil
			})
			first, err := service.RunReplay(context.Background(), executor, test.caseValue)
			if err != nil {
				t.Fatal(err)
			}
			second, err := service.RunReplay(context.Background(), executor, test.caseValue)
			if err != nil {
				t.Fatal(err)
			}
			first.LatencyMS, second.LatencyMS = 0, 0
			if !reflect.DeepEqual(first, second) {
				t.Fatalf("replay unstable: %#v != %#v", first, second)
			}
			if first.Passed != test.pass {
				t.Fatalf("result = %#v", first)
			}
			if test.reason != "" && !hasReason(first.FailureReasons, test.reason) {
				t.Fatalf("missing reason %s: %#v", test.reason, first)
			}
			if test.name == "retry" && first.SynthesisRetries != 1 {
				t.Fatalf("retry result = %#v", first)
			}
		})
	}
}

func TestHistoricalReplayRequiresSeparateExecutor(t *testing.T) {
	service, _ := newTestService(t)
	value := replayCase("historical", testPrincipal("u"), ReplayExpectations{})
	value.Policy = ReplayHistorical
	_, err := service.RunReplay(context.Background(), graphExecutorFunc(func(context.Context, graph.Request) (graph.CampusFinalResult, error) {
		return graph.CampusFinalResult{}, nil
	}), value)
	if !errors.Is(err, ErrHistoricalReplayUnavailable) {
		t.Fatalf("historical error = %v", err)
	}
}

func TestRealQAFixtureAdapterBuildsTenApprovedCases(t *testing.T) {
	fixture := `[` + strings.Join([]string{
		`{"id":"1","dept_id":"dept_jwc","query":"q1","relevant_files":["a.pdf"]}`,
		`{"id":"2","dept_id":"dept_jwc","query":"q2","relevant_files":["a.pdf"]}`,
		`{"id":"3","dept_id":"dept_jwc","query":"q3","relevant_files":["a.pdf"]}`,
		`{"id":"4","dept_id":"dept_jwc","query":"q4","relevant_files":["a.pdf"]}`,
		`{"id":"5","dept_id":"dept_jwc","query":"q5","relevant_files":["a.pdf"]}`,
		`{"id":"6","dept_id":"dept_jwc","query":"q6","relevant_files":["a.pdf"]}`,
		`{"id":"7","dept_id":"dept_jwc","query":"q7","relevant_files":["a.pdf"]}`,
		`{"id":"8","dept_id":"dept_jwc","query":"q8","relevant_files":["a.pdf"]}`,
		`{"id":"9","dept_id":"dept_jwc","query":"q9","relevant_files":["a.pdf"]}`,
		`{"id":"10","dept_id":"dept_jwc","query":"q10","relevant_files":["a.pdf"]}`}, ",") + `]`
	cases, err := LoadQAFixture(bytes.NewBufferString(fixture), "campus-core-v1", testPrincipal("replay"), time.Now().UTC())
	if err != nil || len(cases) != 10 {
		t.Fatalf("cases/error = %d / %v", len(cases), err)
	}
	for _, item := range cases {
		if item.Status != ReplayApproved || item.Policy != ReplayCurrentPolicy || len(item.Expectations.DocumentTitles) != 1 {
			t.Fatalf("case = %#v", item)
		}
	}
	structured := Phase9StructuredCases("campus-core-v1", testPrincipal("replay"), time.Now().UTC())
	if len(structured) != 9 {
		t.Fatalf("structured graph cases = %d, want 9", len(structured))
	}
}

func replayCase(id string, principal auth.Principal, expectations ReplayExpectations) ReplayCase {
	return ReplayCase{ID: id, SuiteName: "test", Status: ReplayApproved, Policy: ReplayCurrentPolicy, Query: "query", Principal: principal, AsOf: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Expectations: expectations}
}
func replayOutput(outcome graph.FinalOutcome, verification graph.VerificationOutcome, departments []fact.DepartmentID, citationDepartment fact.DepartmentID, id evidence.EvidenceID, coverage bool) graph.CampusFinalResult {
	result := graph.CampusFinalResult{Outcome: outcome, IntentType: graph.IntentKnowledgeQuery, DepartmentIDs: departments, Verification: graph.VerificationResult{Outcome: verification, Passed: verification == graph.VerificationPass}, Trace: graph.GlobalTraceData{Coverage: evidence.CoverageReport{Complete: coverage}, Requirements: []evidence.CoverageRequirement{{Key: "answer"}}}}
	if outcome == graph.OutcomeAnswered || id != "" {
		result.Citations = []graph.Citation{{EvidenceID: id, DepartmentID: citationDepartment, DocumentID: "doc-1", DocumentTitle: "policy.pdf"}}
	}
	return result
}
func multiOutput() graph.CampusFinalResult {
	result := replayOutput(graph.OutcomeAnswered, graph.VerificationPass, []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC}, fact.DepartmentJWC, "EV-1", true)
	result.Citations = append(result.Citations, graph.Citation{EvidenceID: "EV-2", DepartmentID: fact.DepartmentCWC, DocumentID: "doc-2"})
	return result
}
func withRetry(result graph.CampusFinalResult) graph.CampusFinalResult {
	result.Trace.Retry.SynthesisRetries = 1
	return result
}
