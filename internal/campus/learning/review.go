package learning

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

var ErrReviewConflict = errors.New("campus candidate review conflict")

type ReleaseCandidate struct {
	ID                 string            `json:"id"`
	CandidateID        string            `json:"candidate_id"`
	CandidateType      CandidateType     `json:"candidate_type"`
	CandidateVersion   string            `json:"candidate_version"`
	ConfigurationRef   string            `json:"configuration_ref"`
	ModelConfiguration map[string]string `json:"model_configuration"`
	RegressionRunID    string            `json:"regression_run_id"`
	ApprovedBy         string            `json:"approved_by"`
	ApprovedAt         time.Time         `json:"approved_at"`
}

type ReviewStore interface {
	ListCandidates(context.Context, CandidateStatus) ([]StrategyCandidate, error)
	GetCandidate(context.Context, string) (StrategyCandidate, error)
	GetRegressionRun(context.Context, string) (RegressionRun, []RegressionResult, error)
	ApproveCandidate(context.Context, StrategyCandidate, RegressionRun, ReleaseCandidate) error
	RejectCandidate(context.Context, string, time.Time) error
	GetReleaseCandidate(context.Context, string) (ReleaseCandidate, error)
}

type ReviewService struct {
	store ReviewStore
	now   func() time.Time
	newID func(string) (string, error)
}

func NewReviewService(store ReviewStore) (*ReviewService, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: review store is required", ErrInvalidArgument)
	}
	return &ReviewService{store: store, now: func() time.Time { return time.Now().UTC() }, newID: randomID}, nil
}

func (s *ReviewService) ListReviewReady(ctx context.Context, principal auth.Principal) ([]StrategyCandidate, error) {
	if !systemAdmin(principal) {
		return nil, ErrForbidden
	}
	return s.store.ListCandidates(ctx, CandidateReviewReady)
}

func (s *ReviewService) Approve(ctx context.Context, principal auth.Principal, candidateID, regressionRunID string) (ReleaseCandidate, error) {
	if !systemAdmin(principal) {
		return ReleaseCandidate{}, ErrForbidden
	}
	candidate, err := s.store.GetCandidate(ctx, strings.TrimSpace(candidateID))
	if err != nil {
		return ReleaseCandidate{}, err
	}
	run, _, err := s.store.GetRegressionRun(ctx, strings.TrimSpace(regressionRunID))
	if err != nil {
		return ReleaseCandidate{}, err
	}
	if candidate.Status != CandidateReviewReady || run.CandidateID != candidate.ID || run.CandidateVersion != candidate.Version || !ReleaseEligible(run) {
		return ReleaseCandidate{}, ErrReviewConflict
	}
	id, err := s.newID("rel_")
	if err != nil {
		return ReleaseCandidate{}, err
	}
	snapshot := ReleaseCandidate{ID: id, CandidateID: candidate.ID, CandidateType: candidate.Type,
		CandidateVersion: candidate.Version, ConfigurationRef: candidate.ConfigurationRef,
		ModelConfiguration: cloneStringMap(run.ModelConfig), RegressionRunID: run.ID,
		ApprovedBy: principal.UserID, ApprovedAt: s.now()}
	if err := s.store.ApproveCandidate(ctx, candidate, run, snapshot); err != nil {
		return ReleaseCandidate{}, err
	}
	return snapshot, nil
}

func (s *ReviewService) Reject(ctx context.Context, principal auth.Principal, candidateID string) error {
	if !systemAdmin(principal) {
		return ErrForbidden
	}
	return s.store.RejectCandidate(ctx, strings.TrimSpace(candidateID), s.now())
}

func systemAdmin(principal auth.Principal) bool {
	return principal.Role == auth.RoleSystemAdmin && principal.IsSystemAdmin
}

func cloneStringMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

type RetentionResult struct {
	Eligible int  `json:"eligible"`
	Deleted  int  `json:"deleted"`
	DryRun   bool `json:"dry_run"`
}

type RetentionStore interface {
	CountExpiredTraces(context.Context, time.Time) (int, error)
	DeleteExpiredTraces(context.Context, time.Time, int) (int, error)
}

type RetentionService struct{ store RetentionStore }

func NewRetentionService(store RetentionStore) (*RetentionService, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: retention store is required", ErrInvalidArgument)
	}
	return &RetentionService{store: store}, nil
}

func (s *RetentionService) Cleanup(ctx context.Context, cutoff time.Time, batchSize int, dryRun bool) (RetentionResult, error) {
	if cutoff.IsZero() || batchSize <= 0 || batchSize > 10000 {
		return RetentionResult{}, fmt.Errorf("%w: cutoff and batch size 1..10000 are required", ErrInvalidArgument)
	}
	eligible, err := s.store.CountExpiredTraces(ctx, cutoff.UTC())
	if err != nil {
		metrics.ObserveCampusRetention(dryRun, false)
		return RetentionResult{}, err
	}
	result := RetentionResult{Eligible: eligible, DryRun: dryRun}
	if dryRun || eligible == 0 {
		metrics.ObserveCampusRetention(dryRun, true)
		return result, nil
	}
	result.Deleted, err = s.store.DeleteExpiredTraces(ctx, cutoff.UTC(), batchSize)
	metrics.ObserveCampusRetention(false, err == nil)
	return result, err
}
