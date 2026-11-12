package portal

import (
	"context"
	"database/sql"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

type loopRecord struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func (s *Service) CandidateRegression(ctx context.Context, principal auth.Principal, id string) (map[string]any, error) {
	if !principal.IsSystemAdmin {
		return nil, auth.ErrForbidden
	}
	store, err := learning.NewMySQLStore(s.db)
	if err != nil {
		return nil, err
	}
	candidate, err := store.GetCandidate(ctx, id)
	if err != nil {
		return nil, err
	}
	var runID string
	err = s.db.QueryRowContext(ctx, `SELECT id FROM campus_regression_runs
		WHERE candidate_id=? AND (status IN ('completed','failed') OR (status='running' AND started_at>?))
		ORDER BY (suite_name=? AND status='completed' AND passed AND improvements>0 AND regressions=0) DESC,
		started_at DESC,id DESC LIMIT 1`, id, time.Now().UTC().Add(-releaseRunTimeout), learning.ReleaseSuite).Scan(&runID)
	if err == sql.ErrNoRows {
		return map[string]any{"candidate": candidate}, nil
	}
	if err != nil {
		return nil, err
	}
	run, results, err := store.GetRegressionRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"candidate": candidate, "run": run, "results": results,
		"release_eligible": run.CandidateVersion == candidate.Version && learning.ReleaseEligible(run)}, nil
}

func (s *Service) FeedbackDetail(ctx context.Context, principal auth.Principal, id string) (map[string]any, error) {
	if !principal.IsSystemAdmin {
		return nil, auth.ErrForbidden
	}
	store, err := learning.NewMySQLStore(s.db)
	if err != nil {
		return nil, err
	}
	feedback, attribution, err := store.GetFeedback(ctx, id)
	if err != nil {
		return nil, err
	}
	trace, err := store.GetTrace(ctx, feedback.TraceID)
	if err != nil {
		return nil, err
	}
	var classification string
	err = s.db.QueryRowContext(ctx, `SELECT reason FROM campus_learning_notes
		WHERE target_id=? AND action='classify' ORDER BY id DESC LIMIT 1`, id).Scan(&classification)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	return map[string]any{"feedback": feedback, "attributions": attribution, "trace": trace, "classification": classification}, nil
}

func (s *Service) ReplayFromFeedback(ctx context.Context, principal auth.Principal, id string) (learning.ReplayCase, error) {
	if !principal.IsSystemAdmin {
		return learning.ReplayCase{}, auth.ErrForbidden
	}
	store, err := learning.NewMySQLStore(s.db)
	if err != nil {
		return learning.ReplayCase{}, err
	}
	feedback, _, err := store.GetFeedback(ctx, id)
	if err != nil {
		return learning.ReplayCase{}, err
	}
	service, err := learning.NewService(store, nil)
	if err != nil {
		return learning.ReplayCase{}, err
	}
	return service.CreateReplayFromTrace(ctx, principal, feedback.TraceID, "admin-feedback", learning.ReplayCurrentPolicy)
}

func (s *Service) loopActivity(ctx context.Context) (map[string][]loopRecord, error) {
	result := make(map[string][]loopRecord)
	for _, item := range []struct{ key, query string }{
		{"feedback", `SELECT f.id,t.query_text,f.feedback_type,f.comment,f.created_at
			FROM campus_feedback f JOIN campus_business_traces t ON t.id=f.trace_id ORDER BY f.created_at DESC,f.id LIMIT 6`},
		{"replays", `SELECT id,input_query,status,suite_name,created_at
			FROM campus_replay_cases WHERE suite_name='admin-feedback' ORDER BY created_at DESC,id LIMIT 6`},
		{"candidates", `SELECT id,description,status,version,created_at
			FROM campus_strategy_candidates ORDER BY created_at DESC,id LIMIT 6`},
	} {
		rows, err := s.db.QueryContext(ctx, item.query)
		if err != nil {
			return nil, err
		}
		records := []loopRecord{}
		for rows.Next() {
			var record loopRecord
			var created time.Time
			if err := rows.Scan(&record.ID, &record.Title, &record.Status, &record.Detail, &created); err != nil {
				rows.Close()
				return nil, err
			}
			records = append(records, record)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		result[item.key] = records
	}
	return result, nil
}
