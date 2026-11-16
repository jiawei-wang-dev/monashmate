package learning

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

func TestVersionedReleaseSuiteAndApprovalBoundary(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/eval/campus_release_v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []ReplayCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if err := ValidateReleaseCases(cases); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"release-v2-refund", "release-v2-follow-up-transcript", "release-v2-cross-department", "release-v2-clarification", "release-v2-permission-denied"} {
		if err := ValidateReleaseCases(slices.DeleteFunc(slices.Clone(cases), func(item ReplayCase) bool { return item.ID == id })); err == nil {
			t.Fatalf("suite accepted without %s", id)
		}
	}

	service, store := newTestService(t)
	store.candidates["candidate"] = StrategyCandidate{ID: "candidate", Status: CandidatePending}
	byQuery := map[string]ReplayCase{}
	for _, item := range cases {
		item.SuiteName = ReleaseSuite
		store.replays[item.ID] = item
		byQuery["replay:"+item.ID] = item
	}
	passing := graphExecutorFunc(func(_ context.Context, request graph.Request) (graph.CampusFinalResult, error) {
		item := byQuery[request.RequestID]
		out := graph.CampusFinalResult{Answer: strings.Join(item.Expectations.RequiredFacts, " "), Outcome: item.Expectations.Outcome, DepartmentIDs: item.Expectations.Departments}
		out.Verification.Outcome = item.Expectations.Verification
		for i, title := range item.Expectations.DocumentTitles {
			out.Citations = append(out.Citations, graph.Citation{EvidenceID: []evidence.EvidenceID{"E1", "E2"}[i], DocumentTitle: title, DepartmentID: item.Expectations.Departments[i]})
		}
		if item.Expectations.PermissionDenied {
			out.Route = &graph.RouteResult{Rejected: []graph.RouteRejection{{DepartmentID: item.StructuredInput.RequestedDepartments[0], Reason: "principal_scope_denied"}}}
		}
		return out, nil
	})
	baseline := graphExecutorFunc(func(ctx context.Context, request graph.Request) (graph.CampusFinalResult, error) {
		out, err := passing.Run(ctx, request)
		if request.RequestID == "replay:release-v2-transcript" {
			out.Outcome = graph.OutcomeLimited
		}
		return out, err
	})
	req := RegressionRequest{SuiteName: ReleaseSuite, SuiteVersion: ReleaseSuiteVersion,
		CandidateID: "candidate", CandidateVersion: "v1", Baseline: passing, Candidate: passing}
	req.CaseID = cases[0].ID
	if _, _, err := service.RunRegression(context.Background(), req); err == nil {
		t.Fatal("partial release suite accepted")
	}
	req.CaseID = ""
	run, _, err := service.RunRegression(context.Background(), req)
	if err != nil || !run.Passed || ReleaseEligible(run) || store.candidates["candidate"].Status != CandidatePending {
		t.Fatalf("unchanged candidate got release eligibility: %#v / %v", run, err)
	}
	req.Baseline = baseline
	run, _, err = service.RunRegression(context.Background(), req)
	if err != nil || !ReleaseEligible(run) || run.Improvements != 1 || store.candidates["candidate"].Status != CandidateReviewReady {
		t.Fatalf("improved candidate not promoted: %#v / %v", run, err)
	}
	denial := byQuery["replay:release-v2-permission-denied"]
	result := evaluateReplay(denial, graph.CampusFinalResult{Outcome: denial.Expectations.Outcome}, 0)
	if result.Passed || denial.Principal.Role != auth.RoleStudent {
		t.Fatal("fallback without an actual scope denial accepted")
	}
}
