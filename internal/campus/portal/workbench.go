package portal

import (
	"context"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

const (
	excerptStrategy   = "campus:evidence-excerpts-v1"
	releaseRunTimeout = 8 * time.Minute
)

type WorkbenchAction struct {
	Action          string   `json:"action"`
	ID              string   `json:"id"`
	ReplayID        string   `json:"replay_id"`
	RunID           string   `json:"run_id"`
	Reason          string   `json:"reason"`
	Outcome         string   `json:"outcome"`
	RequiredFacts   []string `json:"required_facts"`
	ForbiddenClaims []string `json:"forbidden_claims"`
	DocumentIDs     []string `json:"document_ids"`
}

type excerptReplay struct{ baseline learning.GraphExecutor }

func (e excerptReplay) Run(ctx context.Context, request campusgraph.Request) (campusgraph.CampusFinalResult, error) {
	if request.ExecutionMode != campusgraph.ExecutionModeReplay || request.Replay == nil {
		return campusgraph.CampusFinalResult{}, learning.ErrInvalidArgument
	}
	snapshot := *request.Replay
	snapshot.UseEvidenceExcerpts = true
	request.Replay = &snapshot
	return e.baseline.Run(ctx, request)
}

func (s *Service) Workbench(ctx context.Context, principal auth.Principal, input WorkbenchAction) (any, error) {
	if !principal.IsSystemAdmin {
		return nil, auth.ErrForbidden
	}
	input.ID = strings.TrimSpace(input.ID)
	input.Reason = strings.TrimSpace(input.Reason)
	if input.ID == "" || len(input.ID) > 64 || len(input.Reason) > 2000 {
		return nil, learning.ErrInvalidArgument
	}
	store, err := learning.NewMySQLStore(s.db)
	if err != nil {
		return nil, err
	}
	service, err := learning.NewService(store, nil)
	if err != nil {
		return nil, err
	}
	switch input.Action {
	case "propose_excerpts":
		return service.CreateCandidateFromFeedback(ctx, principal, input.ID, "evidence-excerpts-v1", excerptStrategy, "Compare ranked policy excerpts with model-generated answers")
	case "inspect_replay", "approve_replay":
		return s.reviewReplay(ctx, store, input)
	case "regression", "release_regression":
		candidate, err := store.GetCandidate(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if s.replay == nil || candidate.ConfigurationRef != excerptStrategy || (candidate.Status != learning.CandidatePending &&
			!(input.Action == "release_regression" && candidate.Status == learning.CandidateReviewReady)) ||
			(input.Action == "regression" && (input.ReplayID == "" || strings.HasPrefix(candidate.ID, "autocand_"))) {
			return nil, learning.ErrInvalidArgument
		}
		request := learning.RegressionRequest{
			SuiteName: "admin-feedback", SuiteVersion: "v1", CaseID: input.ReplayID, BaselineVersion: "current",
			CandidateID: candidate.ID, CandidateVersion: candidate.Version, Baseline: s.replay, Candidate: excerptReplay{s.replay},
			Policy: learning.GuardrailPolicy{RequireCandidatePass: true, NoCorrectnessRegression: true,
				CitationMustNotDrop: true, CoverageMustNotDrop: true, MaxLatencyIncreaseMS: 3000},
		}
		if input.Action == "release_regression" {
			cases, err := store.ListReplayCases(ctx, learning.ReleaseSuite, learning.ReplayApproved)
			if err != nil {
				return nil, err
			}
			if err := learning.ValidateReleaseCases(cases); err != nil {
				return nil, err
			}
			return s.enqueueRegression(ctx, candidate)
		}
		if !s.regressionMu.TryLock() {
			return nil, learning.ErrReviewConflict
		}
		defer s.regressionMu.Unlock()
		ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
		defer cancel()
		run, results, err := service.RunRegression(ctx, request)
		return map[string]any{"run": run, "results": results}, err
	case "classify":
		if input.Reason != "routing" && input.Reason != "retrieval" && input.Reason != "answer" && input.Reason != "knowledge" {
			return nil, learning.ErrInvalidArgument
		}
		if _, _, err := store.GetFeedback(ctx, input.ID); err != nil {
			return nil, err
		}
		_, err := s.db.ExecContext(ctx, `INSERT INTO campus_learning_notes (target_id,action,actor_id,reason)
			VALUES (?,?,?,?)`, input.ID, input.Action, principal.UserID, input.Reason)
		return map[string]string{"reason": input.Reason}, err
	case "approve", "reject":
		if input.Reason == "" {
			return nil, learning.ErrInvalidArgument
		}
		review, err := learning.NewReviewService(store)
		if err != nil {
			return nil, err
		}
		ctx = learning.WithDecisionNote(ctx, principal.UserID, input.Reason)
		if input.Action == "approve" {
			run, _, loadErr := store.GetRegressionRun(ctx, input.RunID)
			if loadErr != nil {
				return nil, loadErr
			}
			if run.ModelConfig["configuration_sha256"] != s.regressionConfigurationHash() {
				return nil, learning.ErrReviewConflict
			}
			_, err = review.Approve(ctx, principal, input.ID, input.RunID)
		} else {
			err = review.Reject(ctx, principal, input.ID)
		}
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": input.ID}, nil
	default:
		return nil, learning.ErrInvalidArgument
	}
}
