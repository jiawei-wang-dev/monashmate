package learning

import (
	"context"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
)

type reviewStoreStub struct {
	candidate StrategyCandidate
	run       RegressionRun
	release   ReleaseCandidate
	rejected  string
}

func (s *reviewStoreStub) ListCandidates(context.Context, CandidateStatus) ([]StrategyCandidate, error) {
	return []StrategyCandidate{s.candidate}, nil
}
func (s *reviewStoreStub) GetCandidate(context.Context, string) (StrategyCandidate, error) {
	return s.candidate, nil
}
func (s *reviewStoreStub) GetRegressionRun(context.Context, string) (RegressionRun, []RegressionResult, error) {
	return s.run, nil, nil
}
func (s *reviewStoreStub) ApproveCandidate(_ context.Context, _ StrategyCandidate, _ RegressionRun, release ReleaseCandidate) error {
	s.release = release
	return nil
}
func (s *reviewStoreStub) RejectCandidate(_ context.Context, id string, _ time.Time) error {
	s.rejected = id
	return nil
}
func (s *reviewStoreStub) GetReleaseCandidate(context.Context, string) (ReleaseCandidate, error) {
	return s.release, nil
}

func TestReviewServiceRequiresPassingRegressionAndSystemAdmin(t *testing.T) {
	store := &reviewStoreStub{candidate: StrategyCandidate{ID: "candidate", Type: CandidateRetrieval,
		Version: "v2", ConfigurationRef: "config:v2", Status: CandidateReviewReady},
		run: RegressionRun{ID: "run", CandidateID: "candidate", CandidateVersion: "v2", Status: "completed",
			Passed: true, SuiteName: ReleaseSuite, SuiteVersion: ReleaseSuiteVersion, Improvements: 1, Policy: GuardrailPolicy{RequireCandidatePass: true}, Metrics: map[string]float64{"candidate_pass_rate": 1, "release_suite_validated": 1}, ModelConfig: map[string]string{"model": "provider-model"}}}
	service, err := NewReviewService(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Approve(context.Background(), auth.Principal{UserID: "student", Role: auth.RoleStudent}, "candidate", "run"); err != ErrForbidden {
		t.Fatalf("student approval error=%v", err)
	}
	admin := auth.Principal{UserID: "admin", Role: auth.RoleSystemAdmin, IsSystemAdmin: true}
	release, err := service.Approve(context.Background(), admin, "candidate", "run")
	if err != nil {
		t.Fatal(err)
	}
	if release.CandidateID != "candidate" || release.RegressionRunID != "run" || release.ApprovedBy != "admin" || release.ModelConfiguration["model"] != "provider-model" {
		t.Fatalf("release snapshot=%#v", release)
	}
	store.run.Regressions = 1
	if _, err := service.Approve(context.Background(), admin, "candidate", "run"); err != ErrReviewConflict {
		t.Fatalf("regressing candidate approval error=%v", err)
	}
}

type retentionStoreStub struct{ count, deleted int }

func (s *retentionStoreStub) CountExpiredTraces(context.Context, time.Time) (int, error) {
	return s.count, nil
}
func (s *retentionStoreStub) DeleteExpiredTraces(context.Context, time.Time, int) (int, error) {
	return s.deleted, nil
}

func TestRetentionCleanupDryRunAndBatch(t *testing.T) {
	store := &retentionStoreStub{count: 12, deleted: 5}
	service, err := NewRetentionService(store)
	if err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	dry, err := service.Cleanup(context.Background(), cutoff, 5, true)
	if err != nil || dry.Eligible != 12 || dry.Deleted != 0 || !dry.DryRun {
		t.Fatalf("dry=%#v err=%v", dry, err)
	}
	live, err := service.Cleanup(context.Background(), cutoff, 5, false)
	if err != nil || live.Deleted != 5 || live.DryRun {
		t.Fatalf("live=%#v err=%v", live, err)
	}
}
