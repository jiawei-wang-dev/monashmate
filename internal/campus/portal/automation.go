package portal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

const (
	automationInterval  = 15 * time.Minute
	automationThreshold = 3
	automationCaseLimit = 3
	automationLock      = "monashmate_campus_learning_automation_v1"
)

func (s *Service) RunLearningAutomation(ctx context.Context, logger *slog.Logger) {
	if !s.automationEnabled {
		<-ctx.Done()
		return
	}
	ticker := time.NewTicker(automationInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.learningTick(ctx); err != nil && ctx.Err() == nil {
			logger.Warn("Campus learning evaluation failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Only generation gaps can propose the allowlisted excerpt strategy.
type feedbackCluster struct {
	department  string
	feedbackIDs []string
	count       int
}

func (s *Service) learningTick(ctx context.Context) error {
	if s.replay == nil || !s.regressionMu.TryLock() {
		return nil
	}
	defer s.regressionMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var locked sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", automationLock).Scan(&locked); err != nil {
		return err
	}
	if !locked.Valid || locked.Int64 != 1 {
		return nil
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(cleanup, "SELECT RELEASE_LOCK(?)", automationLock); err != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()

	now := time.Now().UTC()
	year, week := now.ISOWeek()
	cohort := fmt.Sprintf("%04d-W%02d", year, week)
	clusters, err := s.feedbackClusters(ctx, now.AddDate(0, 0, -30))
	if err != nil {
		return err
	}
	store, err := learning.NewMySQLStore(s.db)
	if err != nil {
		return err
	}
	service, err := learning.NewService(store, nil)
	if err != nil {
		return err
	}
	cases, err := store.ListReplayCases(ctx, "admin-feedback", learning.ReplayApproved)
	if err != nil {
		return err
	}
	for _, cluster := range clusters {
		hash := sha256.Sum256([]byte(excerptStrategy + ":" + cohort + ":" + cluster.department))
		id := fmt.Sprintf("autocand_%x", hash[:16])
		candidate, err := store.GetCandidate(ctx, id)
		if errors.Is(err, learning.ErrNotFound) {
			candidate = learning.StrategyCandidate{ID: id, SourceFeedbackID: cluster.feedbackIDs[0],
				Type: learning.CandidateSynthesisVerify, Version: "evidence-excerpts-v1",
				ConfigurationRef: excerptStrategy, Status: learning.CandidatePending, CreatedAt: now, UpdatedAt: now,
				Description: fmt.Sprintf("Automatic evidence-excerpt proposal for %s (%d feedback traces)", cluster.department, cluster.count)}
			if err := store.CreateCandidate(ctx, candidate); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		for _, feedbackID := range cluster.feedbackIDs {
			if err := s.ensureReplayDraft(ctx, store, service, feedbackID); err != nil {
				return err
			}
		}
		if candidate.Status != learning.CandidatePending {
			continue
		}
		ids := approvedClusterCases(cases, cluster.department)
		if len(ids) < 2 {
			continue
		}
		var completed int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM campus_regression_runs WHERE candidate_id=? AND suite_name='admin-feedback' AND status='completed'", id).Scan(&completed); err != nil {
			return err
		}
		if completed != 0 {
			continue
		}
		_, _, err = service.RunRegression(ctx, learning.RegressionRequest{
			SuiteName: "admin-feedback", SuiteVersion: "v1", CaseIDs: ids, BaselineVersion: "current",
			CandidateID: id, CandidateVersion: candidate.Version, Baseline: s.replay, Candidate: excerptReplay{s.replay},
			Policy: learning.GuardrailPolicy{RequireCandidatePass: true, NoCorrectnessRegression: true,
				CitationMustNotDrop: true, CoverageMustNotDrop: true, MaxLatencyIncreaseMS: 3000},
		})
		return err
	}
	return nil
}

func (s *Service) ensureReplayDraft(ctx context.Context, store *learning.MySQLStore, service *learning.Service, feedbackID string) error {
	feedback, _, err := store.GetFeedback(ctx, feedbackID)
	if err != nil {
		return err
	}
	var existing int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM campus_replay_cases
		WHERE suite_name='admin-feedback' AND source_trace_id=?`, feedback.TraceID).Scan(&existing); err != nil || existing > 0 {
		return err
	}
	_, err = service.CreateReplayFromTrace(ctx, auth.Principal{UserID: feedback.UserID, Role: auth.RoleStudent},
		feedback.TraceID, "admin-feedback", learning.ReplayCurrentPolicy)
	return err
}

func (s *Service) feedbackClusters(ctx context.Context, since time.Time) ([]feedbackCluster, error) {
	rows, err := s.db.QueryContext(ctx, `WITH distinct_traces AS (
		SELECT JSON_UNQUOTE(JSON_EXTRACT(t.route_summary,'$.department_ids[0]')) AS department,
		f.trace_id, MIN(f.id) AS feedback_id, MAX(f.created_at) AS submitted_at
		FROM campus_feedback f JOIN campus_feedback_attributions a ON a.feedback_id=f.id
		JOIN campus_business_traces t ON t.id=f.trace_id
		WHERE f.feedback_type='not_helpful' AND a.is_primary=TRUE AND COALESCE((SELECT CASE n.reason WHEN 'answer' THEN 'generation_gap' WHEN 'routing' THEN 'intent_gap'
			WHEN 'retrieval' THEN 'retrieval_gap' WHEN 'knowledge' THEN 'knowledge_gap' END
			FROM campus_learning_notes n WHERE n.target_id COLLATE utf8mb4_unicode_ci=f.id AND n.action='classify' ORDER BY n.id DESC LIMIT 1),
			a.gap_type)='generation_gap'
		AND f.created_at>=? AND JSON_LENGTH(JSON_EXTRACT(t.route_summary,'$.department_ids'))=1
		GROUP BY department,f.trace_id
	), ranked AS (
		SELECT department,feedback_id,COUNT(*) OVER (PARTITION BY department) AS trace_count,
		ROW_NUMBER() OVER (PARTITION BY department ORDER BY submitted_at DESC,feedback_id) AS position
		FROM distinct_traces
	)
	SELECT department,feedback_id,trace_count FROM ranked WHERE trace_count>=? AND position<=?
	ORDER BY trace_count DESC,department,position`, since, automationThreshold, automationCaseLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var clusters []feedbackCluster
	for rows.Next() {
		var department, feedbackID string
		var count int
		if err := rows.Scan(&department, &feedbackID, &count); err != nil {
			return nil, err
		}
		if len(clusters) == 0 || clusters[len(clusters)-1].department != department {
			clusters = append(clusters, feedbackCluster{department: department, count: count})
		}
		cluster := &clusters[len(clusters)-1]
		cluster.feedbackIDs = append(cluster.feedbackIDs, feedbackID)
	}
	return clusters, rows.Err()
}

func approvedClusterCases(cases []learning.ReplayCase, department string) []string {
	var ids []string
	seen := make(map[string]bool)
	for _, item := range cases {
		if item.Status != learning.ReplayApproved || item.Policy != learning.ReplayCurrentPolicy ||
			item.Expectations.Outcome != campusgraph.OutcomeAnswered || len(item.Expectations.DocumentIDs) == 0 ||
			len(item.Expectations.Departments) != 1 || string(item.Expectations.Departments[0]) != department ||
			seen[item.Query] {
			continue
		}
		seen[item.Query] = true
		ids = append(ids, item.ID)
		if len(ids) == automationCaseLimit {
			break
		}
	}
	return ids
}
