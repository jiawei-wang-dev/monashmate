package learning

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

type hitlStoreStub struct {
	mu    sync.Mutex
	value HITLCase
}

func (s *hitlStoreStub) CreateHITLCase(_ context.Context, value HITLCase) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.value = value
	return nil
}
func (s *hitlStoreStub) GetHITLCase(_ context.Context, id string) (HITLCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.value.ID != id {
		return HITLCase{}, ErrNotFound
	}
	return s.value, nil
}
func (s *hitlStoreStub) ListHITLCases(context.Context, HITLStatus, int) ([]HITLCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return []HITLCase{s.value}, nil
}
func (s *hitlStoreStub) TransitionHITLCase(_ context.Context, id string, target HITLStatus, allowed []HITLStatus,
	reviewerID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.value.ID != id {
		return ErrNotFound
	}
	permitted := false
	for _, status := range allowed {
		permitted = permitted || status == s.value.Status
	}
	if !permitted {
		return ErrHITLConflict
	}
	s.value.Status, s.value.ReviewerID, s.value.ReviewedAt = target, reviewerID, &at
	return nil
}

func TestHITLLifecycleIsAdminOnlyAndHasNoAutomaticSideEffects(t *testing.T) {
	store := &hitlStoreStub{}
	service, err := NewHITLService(store)
	if err != nil {
		t.Fatal(err)
	}
	service.newID = func(string) (string, error) { return "hitl_example", nil }
	service.now = func() time.Time { return time.Date(2026, 10, 22, 1, 2, 3, 0, time.UTC) }
	owner := auth.Principal{UserID: "student", Role: auth.RoleStudent}
	value, err := service.CreateFromResult(context.Background(), owner, graph.CampusFinalResult{
		TraceID: "trace", SessionID: "session", Outcome: graph.OutcomeHITL,
		DepartmentIDs: []fact.DepartmentID{fact.DepartmentJWC},
		HITL: &graph.HITLResult{Reason: "evidence_conflict", RelevantEvidenceIDs: []evidence.EvidenceID{"EV-abc"},
			MissingRequirements: []string{"deadline"}, ConflictSummary: "authoritative sources conflict"},
	})
	if err != nil || value.Status != HITLPendingReview || value.UserID != owner.UserID {
		t.Fatalf("case=%#v error=%v", value, err)
	}
	if _, err := service.Get(context.Background(), owner, value.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ordinary user access error=%v", err)
	}
	admin := auth.Principal{UserID: "admin", Role: auth.RoleSystemAdmin, IsSystemAdmin: true}
	if err := service.Review(context.Background(), admin, value.ID, HITLApproved); err != nil {
		t.Fatal(err)
	}
	if err := service.Review(context.Background(), admin, value.ID, HITLRejected); !errors.Is(err, ErrHITLConflict) {
		t.Fatalf("second review error=%v", err)
	}
	if err := service.Resolve(context.Background(), admin, value.ID); err != nil {
		t.Fatal(err)
	}
	resolved, err := service.Get(context.Background(), admin, value.ID)
	if err != nil || resolved.Status != HITLResolved || resolved.ReviewerID != admin.UserID {
		t.Fatalf("resolved=%#v error=%v", resolved, err)
	}
}
