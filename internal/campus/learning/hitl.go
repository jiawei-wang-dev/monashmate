package learning

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

type hitlPersistence interface {
	CreateHITLCase(context.Context, HITLCase) error
	GetHITLCase(context.Context, string) (HITLCase, error)
	ListHITLCases(context.Context, HITLStatus, int) ([]HITLCase, error)
	TransitionHITLCase(context.Context, string, HITLStatus, []HITLStatus, string, time.Time) error
}

type HITLService struct {
	store hitlPersistence
	now   func() time.Time
	newID func(string) (string, error)
}

func NewHITLService(store hitlPersistence) (*HITLService, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: HITL store is required", ErrInvalidArgument)
	}
	return &HITLService{store: store, now: func() time.Time { return time.Now().UTC() }, newID: randomID}, nil
}

func (s *HITLService) CreateFromResult(ctx context.Context, principal auth.Principal, result graph.CampusFinalResult) (HITLCase, error) {
	if result.Outcome != graph.OutcomeHITL || result.HITL == nil || strings.TrimSpace(result.TraceID) == "" ||
		strings.TrimSpace(result.SessionID) == "" || strings.TrimSpace(principal.UserID) == "" {
		return HITLCase{}, fmt.Errorf("%w: complete HITL result and owner are required", ErrInvalidArgument)
	}
	id, err := s.newID("hitl_")
	if err != nil {
		return HITLCase{}, err
	}
	value := HITLCase{ID: id, TraceID: result.TraceID, SessionID: result.SessionID, UserID: principal.UserID,
		Reason: strings.TrimSpace(result.HITL.Reason), DepartmentIDs: append([]fact.DepartmentID(nil), result.DepartmentIDs...),
		EvidenceIDs:         append([]evidence.EvidenceID(nil), result.HITL.RelevantEvidenceIDs...),
		MissingRequirements: append([]string(nil), result.HITL.MissingRequirements...),
		ConflictSummary:     strings.TrimSpace(result.HITL.ConflictSummary), Status: HITLPendingReview, CreatedAt: s.now()}
	if value.Reason == "" {
		return HITLCase{}, fmt.Errorf("%w: HITL reason is required", ErrInvalidArgument)
	}
	if err := s.store.CreateHITLCase(ctx, value); err != nil {
		return HITLCase{}, err
	}
	return value, nil
}

func (s *HITLService) Get(ctx context.Context, principal auth.Principal, id string) (HITLCase, error) {
	if err := requireSystemAdmin(principal); err != nil {
		return HITLCase{}, err
	}
	return s.store.GetHITLCase(ctx, strings.TrimSpace(id))
}

func (s *HITLService) List(ctx context.Context, principal auth.Principal, status HITLStatus, limit int) ([]HITLCase, error) {
	if err := requireSystemAdmin(principal); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	return s.store.ListHITLCases(ctx, status, limit)
}

func (s *HITLService) Review(ctx context.Context, principal auth.Principal, id string, status HITLStatus) error {
	if err := requireSystemAdmin(principal); err != nil {
		return err
	}
	if status != HITLApproved && status != HITLRejected {
		return ErrInvalidArgument
	}
	return s.store.TransitionHITLCase(ctx, strings.TrimSpace(id), status, []HITLStatus{HITLPendingReview}, principal.UserID, s.now())
}

func (s *HITLService) Resolve(ctx context.Context, principal auth.Principal, id string) error {
	if err := requireSystemAdmin(principal); err != nil {
		return err
	}
	return s.store.TransitionHITLCase(ctx, strings.TrimSpace(id), HITLResolved, []HITLStatus{HITLApproved, HITLRejected}, principal.UserID, s.now())
}

func requireSystemAdmin(principal auth.Principal) error {
	if principal.Role != auth.RoleSystemAdmin && !principal.IsSystemAdmin {
		return ErrForbidden
	}
	return nil
}
