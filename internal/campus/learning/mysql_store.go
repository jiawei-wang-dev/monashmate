package learning

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

type MySQLStore struct{ db *sql.DB }

func NewMySQLStore(db *sql.DB) (*MySQLStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database is required", ErrInvalidArgument)
	}
	return &MySQLStore{db: db}, nil
}

func (s *MySQLStore) CreateTrace(ctx context.Context, value graph.BusinessTraceStart) error {
	emptyObject := jsonBytes(map[string]any{})
	emptyArray := jsonBytes([]any{})
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: begin business trace: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO campus_business_traces (
		id, request_id, response_id, session_id, user_id, execution_mode, query_text, structured_input,
		principal_snapshot, as_of, status, intent_summary, route_summary, department_summary,
		evidence_summary, coverage_summary, context_summary, synthesis_summary, verification_summary,
		finalize_summary, degraded_flags, latency_summary, strategy_versions, started_at, retention_until
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'running', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		value.TraceID, value.RequestID, value.ResponseID, value.SessionID, value.UserID, value.Mode, value.Query,
		jsonBytes(value.StructuredInput), jsonBytes(value.Principal), value.AsOf, emptyObject, emptyObject, emptyArray,
		emptyArray, emptyObject, emptyObject, emptyObject, emptyObject, emptyObject, emptyObject, emptyObject,
		jsonBytes(value.StrategyVersions), value.StartedAt, value.RetentionUntil)
	if err != nil {
		return fmt.Errorf("%w: create business trace: %v", ErrUnavailable, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO campus_business_trace_events
		(trace_id, sequence, event_type, occurred_at, department_id, outcome, payload)
		VALUES (?, 1, ?, ?, NULL, 'running', ?)`, value.TraceID, graph.EventTraceStarted,
		value.StartedAt, jsonBytes(map[string]any{"mode": value.Mode})); err != nil {
		return fmt.Errorf("%w: create trace start event: %v", ErrUnavailable, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE campus_business_traces SET next_event_sequence = 2 WHERE id = ?`, value.TraceID); err != nil {
		return fmt.Errorf("%w: initialize trace event sequence: %v", ErrUnavailable, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit business trace: %v", ErrUnavailable, err)
	}
	return nil
}

func (s *MySQLStore) AppendTraceEvent(ctx context.Context, traceID string, value graph.BusinessTraceEvent) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: begin trace event: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	var sequence int
	if err := tx.QueryRowContext(ctx, `SELECT next_event_sequence FROM campus_business_traces WHERE id = ? FOR UPDATE`, traceID).Scan(&sequence); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("%w: lock trace sequence: %v", ErrUnavailable, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO campus_business_trace_events
		(trace_id, sequence, event_type, occurred_at, department_id, outcome, payload)
		VALUES (?, ?, ?, ?, NULLIF(?, ''), ?, ?)`, traceID, sequence, value.Type, value.Timestamp,
		value.DepartmentID, value.Outcome, jsonBytes(value.Payload)); err != nil {
		return fmt.Errorf("%w: append trace event: %v", ErrUnavailable, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE campus_business_traces SET next_event_sequence = ? WHERE id = ?`, sequence+1, traceID); err != nil {
		return fmt.Errorf("%w: advance trace sequence: %v", ErrUnavailable, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit trace event: %v", ErrUnavailable, err)
	}
	return nil
}

func (s *MySQLStore) CompleteTrace(ctx context.Context, traceID string, value graph.BusinessTraceCompletion) error {
	snapshot := value.Snapshot
	result, err := s.db.ExecContext(ctx, `UPDATE campus_business_traces SET
		status = ?, outcome = ?, error_code = ?, intent_summary = ?, route_summary = ?, department_summary = ?,
		evidence_summary = ?, coverage_summary = ?, context_summary = ?, synthesis_summary = ?,
		verification_summary = ?, finalize_summary = ?, degraded_flags = ?, latency_summary = ?,
		strategy_versions = ?, completed_at = ? WHERE id = ?`,
		value.Status, value.Outcome, value.ErrorCode, jsonBytes(snapshot.Intent), jsonBytes(snapshot.Route),
		jsonBytes(snapshot.DepartmentRuns), jsonBytes(snapshot.Evidence), jsonBytes(snapshot.Coverage),
		jsonBytes(snapshot.Context), jsonBytes(snapshot.Synthesis), jsonBytes(snapshot.Verification),
		jsonBytes(snapshot.Finalize), jsonBytes(snapshot.Degraded), jsonBytes(snapshot.Latency),
		jsonBytes(snapshot.StrategyVersions), value.CompletedAt, traceID)
	if err != nil {
		return fmt.Errorf("%w: complete business trace: %v", ErrUnavailable, err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *MySQLStore) GetTrace(ctx context.Context, traceID string) (BusinessTrace, error) {
	var result BusinessTrace
	var mode, outcome string
	var completed sql.NullTime
	var structured, principal, intent, route, departments, evidenceSummary, coverage, contextSummary []byte
	var synthesis, verification, finalize, degraded, latency, strategies []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, request_id, response_id, session_id, user_id, execution_mode,
		query_text, structured_input, principal_snapshot, as_of, status, outcome, error_code,
		intent_summary, route_summary, department_summary, evidence_summary, coverage_summary,
		context_summary, synthesis_summary, verification_summary, finalize_summary, degraded_flags,
		latency_summary, strategy_versions, started_at, completed_at, retention_until
		FROM campus_business_traces WHERE id = ?`, traceID).Scan(&result.Start.TraceID, &result.Start.RequestID,
		&result.Start.ResponseID, &result.Start.SessionID, &result.Start.UserID, &mode, &result.Start.Query,
		&structured, &principal, &result.Start.AsOf, &result.Status, &outcome, &result.ErrorCode,
		&intent, &route, &departments, &evidenceSummary, &coverage, &contextSummary, &synthesis,
		&verification, &finalize, &degraded, &latency, &strategies, &result.Start.StartedAt, &completed,
		&result.Start.RetentionUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return BusinessTrace{}, ErrNotFound
	}
	if err != nil {
		return BusinessTrace{}, fmt.Errorf("%w: get business trace: %v", ErrUnavailable, err)
	}
	result.Start.Mode, result.Outcome = graph.ExecutionMode(mode), graph.FinalOutcome(outcome)
	for _, item := range []struct {
		data   []byte
		target any
	}{
		{structured, &result.Start.StructuredInput}, {principal, &result.Start.Principal},
		{intent, &result.Snapshot.Intent}, {route, &result.Snapshot.Route},
		{departments, &result.Snapshot.DepartmentRuns}, {evidenceSummary, &result.Snapshot.Evidence},
		{coverage, &result.Snapshot.Coverage}, {contextSummary, &result.Snapshot.Context},
		{synthesis, &result.Snapshot.Synthesis}, {verification, &result.Snapshot.Verification},
		{finalize, &result.Snapshot.Finalize}, {degraded, &result.Snapshot.Degraded},
		{latency, &result.Snapshot.Latency}, {strategies, &result.Snapshot.StrategyVersions},
	} {
		if err := decodeJSON(item.data, item.target); err != nil {
			return BusinessTrace{}, err
		}
	}
	result.Start.StrategyVersions = result.Snapshot.StrategyVersions
	if completed.Valid {
		result.CompletedAt = &completed.Time
	}
	return result, nil
}

func (s *MySQLStore) FindLatestTraceBySession(ctx context.Context, userID, sessionID, query string) (BusinessTrace, error) {
	var traceID string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM campus_business_traces
		WHERE user_id = ? AND session_id = ? AND query_text = ? AND status IN ('completed', 'hitl')
		ORDER BY started_at DESC, id DESC LIMIT 1`, userID, sessionID, query).Scan(&traceID)
	if errors.Is(err, sql.ErrNoRows) {
		return BusinessTrace{}, ErrNotFound
	}
	if err != nil {
		return BusinessTrace{}, fmt.Errorf("%w: resolve feedback trace: %v", ErrUnavailable, err)
	}
	return s.GetTrace(ctx, traceID)
}

func (s *MySQLStore) ListTraceEvents(ctx context.Context, traceID string) ([]TraceEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT trace_id, sequence, event_type, occurred_at,
		COALESCE(department_id, ''), outcome, payload FROM campus_business_trace_events
		WHERE trace_id = ? ORDER BY sequence`, traceID)
	if err != nil {
		return nil, fmt.Errorf("%w: list trace events: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	result := []TraceEvent{}
	for rows.Next() {
		var item TraceEvent
		if err := rows.Scan(&item.TraceID, &item.Sequence, &item.Type, &item.OccurredAt,
			&item.DepartmentID, &item.Outcome, &item.Payload); err != nil {
			return nil, fmt.Errorf("%w: scan trace event: %v", ErrUnavailable, err)
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *MySQLStore) CreateFeedback(ctx context.Context, value Feedback, attributions []Attribution) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: begin feedback: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO campus_feedback
		(id, trace_id, response_id, session_id, user_id, feedback_type, reason, comment, correction,
		evidence_ids, claim_ids, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		value.ID, value.TraceID, value.ResponseID, value.SessionID, value.UserID, value.Type, value.Reason,
		value.Comment, value.Correction, jsonBytes(value.EvidenceIDs), jsonBytes(value.ClaimIDs), value.CreatedAt); err != nil {
		return fmt.Errorf("%w: create feedback: %v", ErrUnavailable, err)
	}
	for _, item := range attributions {
		if _, err := tx.ExecContext(ctx, `INSERT INTO campus_feedback_attributions
			(feedback_id, gap_type, is_primary, confidence, source, reason_code, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, value.ID, item.Gap, item.Primary, item.Confidence,
			item.Source, item.ReasonCode, value.CreatedAt); err != nil {
			return fmt.Errorf("%w: create feedback attribution: %v", ErrUnavailable, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit feedback: %v", ErrUnavailable, err)
	}
	return nil
}

func (s *MySQLStore) GetFeedback(ctx context.Context, id string) (Feedback, []Attribution, error) {
	var value Feedback
	var feedbackType, reason string
	var evidenceIDs, claimIDs []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, trace_id, response_id, session_id, user_id, feedback_type,
		reason, comment, correction, evidence_ids, claim_ids, created_at FROM campus_feedback WHERE id = ?`, id).Scan(
		&value.ID, &value.TraceID, &value.ResponseID, &value.SessionID, &value.UserID, &feedbackType,
		&reason, &value.Comment, &value.Correction, &evidenceIDs, &claimIDs, &value.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Feedback{}, nil, ErrNotFound
	}
	if err != nil {
		return Feedback{}, nil, fmt.Errorf("%w: get feedback: %v", ErrUnavailable, err)
	}
	value.Type, value.Reason = FeedbackType(feedbackType), FeedbackReason(reason)
	if err := decodeJSON(evidenceIDs, &value.EvidenceIDs); err != nil {
		return Feedback{}, nil, err
	}
	if err := decodeJSON(claimIDs, &value.ClaimIDs); err != nil {
		return Feedback{}, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT gap_type, is_primary, confidence, source, reason_code
		FROM campus_feedback_attributions WHERE feedback_id = ? ORDER BY is_primary DESC, gap_type`, id)
	if err != nil {
		return Feedback{}, nil, fmt.Errorf("%w: list attributions: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	attributions := []Attribution{}
	for rows.Next() {
		var item Attribution
		if err := rows.Scan(&item.Gap, &item.Primary, &item.Confidence, &item.Source, &item.ReasonCode); err != nil {
			return Feedback{}, nil, fmt.Errorf("%w: scan attribution: %v", ErrUnavailable, err)
		}
		attributions = append(attributions, item)
	}
	return value, attributions, rows.Err()
}

func (s *MySQLStore) CreateCandidate(ctx context.Context, value StrategyCandidate) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO campus_strategy_candidates
		(id, source_feedback_id, candidate_type, version, configuration_ref, description, status, created_at, updated_at)
		VALUES (?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?)`, value.ID, value.SourceFeedbackID, value.Type,
		value.Version, value.ConfigurationRef, value.Description, value.Status, value.CreatedAt, value.UpdatedAt)
	return wrapStoreError(err, "create strategy candidate")
}

func (s *MySQLStore) UpdateCandidateStatus(ctx context.Context, id string, status CandidateStatus, at time.Time) error {
	query := `UPDATE campus_strategy_candidates SET status = ?, updated_at = ? WHERE id = ?`
	if status == CandidateReviewReady {
		query += " AND status IN ('candidate','review_ready')"
	}
	result, err := s.db.ExecContext(ctx, query, status, at, id)
	return wrapUpdateError(result, err, "update strategy candidate")
}

func (s *MySQLStore) GetCandidate(ctx context.Context, id string) (StrategyCandidate, error) {
	var value StrategyCandidate
	err := s.db.QueryRowContext(ctx, `SELECT id, COALESCE(source_feedback_id, ''), candidate_type, version,
		configuration_ref, description, status, created_at, updated_at FROM campus_strategy_candidates WHERE id = ?`, id).Scan(
		&value.ID, &value.SourceFeedbackID, &value.Type, &value.Version, &value.ConfigurationRef,
		&value.Description, &value.Status, &value.CreatedAt, &value.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return StrategyCandidate{}, ErrNotFound
	}
	if err != nil {
		return StrategyCandidate{}, fmt.Errorf("%w: get strategy candidate: %v", ErrUnavailable, err)
	}
	return value, nil
}

func (s *MySQLStore) ListCandidates(ctx context.Context, status CandidateStatus) ([]StrategyCandidate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(source_feedback_id, ''), candidate_type, version,
		configuration_ref, description, status, created_at, updated_at FROM campus_strategy_candidates
		WHERE status = ? ORDER BY created_at, id`, status)
	if err != nil {
		return nil, fmt.Errorf("%w: list strategy candidates: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	values := []StrategyCandidate{}
	for rows.Next() {
		var value StrategyCandidate
		if err := rows.Scan(&value.ID, &value.SourceFeedbackID, &value.Type, &value.Version,
			&value.ConfigurationRef, &value.Description, &value.Status, &value.CreatedAt, &value.UpdatedAt); err != nil {
			return nil, fmt.Errorf("%w: scan strategy candidate: %v", ErrUnavailable, err)
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *MySQLStore) ApproveCandidate(ctx context.Context, candidate StrategyCandidate, run RegressionRun, release ReleaseCandidate) error {
	if !ReleaseEligible(run) || run.CandidateVersion != candidate.Version {
		return ErrReviewConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: begin candidate approval: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	var currentStatus, currentVersion, currentRef string
	if err := tx.QueryRowContext(ctx, `SELECT status,version,configuration_ref FROM campus_strategy_candidates WHERE id = ? FOR UPDATE`, candidate.ID).Scan(&currentStatus, &currentVersion, &currentRef); err != nil {
		return wrapReadError(err, "lock candidate")
	}
	var locked RegressionRun
	var policy, metrics, model []byte
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(candidate_id,''),candidate_version,suite_name,suite_version,
		status,passed,regressions,improvements,policy,metric_summary,model_config
		FROM campus_regression_runs WHERE id=? FOR UPDATE`, run.ID).
		Scan(&locked.CandidateID, &locked.CandidateVersion, &locked.SuiteName, &locked.SuiteVersion, &locked.Status, &locked.Passed,
			&locked.Regressions, &locked.Improvements, &policy, &metrics, &model); err != nil {
		return wrapReadError(err, "lock regression run")
	}
	if err := json.Unmarshal(policy, &locked.Policy); err != nil {
		return err
	}
	if err := json.Unmarshal(metrics, &locked.Metrics); err != nil {
		return err
	}
	if err := json.Unmarshal(model, &locked.ModelConfig); err != nil {
		return err
	}
	if CandidateStatus(currentStatus) != CandidateReviewReady || currentVersion != candidate.Version || currentRef != candidate.ConfigurationRef ||
		locked.CandidateID != candidate.ID || locked.CandidateVersion != currentVersion || !ReleaseEligible(locked) {
		return ErrReviewConflict
	}
	var latest string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM campus_regression_runs WHERE candidate_id=? AND suite_name=?
		ORDER BY started_at DESC,id DESC LIMIT 1 FOR UPDATE`, candidate.ID, ReleaseSuite).Scan(&latest); err != nil {
		return err
	}
	if latest != run.ID {
		return ErrReviewConflict
	}
	var jobStatus, jobRun, jobConfiguration string
	if err := tx.QueryRowContext(ctx, `SELECT status,COALESCE(run_id,''),configuration_sha256
		FROM campus_regression_jobs WHERE candidate_id=? FOR UPDATE`, candidate.ID).
		Scan(&jobStatus, &jobRun, &jobConfiguration); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrReviewConflict
		}
		return err
	}
	if jobStatus != "completed" || jobRun != run.ID || jobConfiguration != locked.ModelConfig["configuration_sha256"] ||
		locked.ModelConfig["configuration_sha256"] != run.ModelConfig["configuration_sha256"] {
		return ErrReviewConflict
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO campus_release_candidates
		(id, candidate_id, candidate_type, candidate_version, configuration_ref, model_configuration,
		 regression_run_id, approved_by, approved_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		release.ID, release.CandidateID, release.CandidateType, release.CandidateVersion, release.ConfigurationRef,
		jsonBytes(release.ModelConfiguration), release.RegressionRunID, release.ApprovedBy, release.ApprovedAt); err != nil {
		return wrapStoreError(err, "create release candidate")
	}
	result, err := tx.ExecContext(ctx, `UPDATE campus_strategy_candidates SET status = ?, updated_at = ?
		WHERE id = ? AND status = ?`, CandidateApproved, release.ApprovedAt, candidate.ID, CandidateReviewReady)
	if err != nil {
		return wrapStoreError(err, "approve strategy candidate")
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return ErrReviewConflict
	}
	if err := saveDecisionNote(ctx, tx, candidate.ID, "approve"); err != nil {
		return wrapStoreError(err, "save approval reason")
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit candidate approval: %v", ErrUnavailable, err)
	}
	return nil
}

func (s *MySQLStore) RejectCandidate(ctx context.Context, id string, at time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return wrapStoreError(err, "begin strategy rejection")
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE campus_strategy_candidates SET status = ?, updated_at = ?
		WHERE id = ? AND status = ?`, CandidateRejected, at, id, CandidateReviewReady)
	if err != nil {
		return wrapStoreError(err, "reject strategy candidate")
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return ErrReviewConflict
	}
	if err := saveDecisionNote(ctx, tx, id, "reject"); err != nil {
		return wrapStoreError(err, "save rejection reason")
	}
	return tx.Commit()
}

func (s *MySQLStore) GetReleaseCandidate(ctx context.Context, id string) (ReleaseCandidate, error) {
	var value ReleaseCandidate
	var model []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, candidate_id, candidate_type, candidate_version,
		configuration_ref, model_configuration, regression_run_id, approved_by, approved_at
		FROM campus_release_candidates WHERE id = ?`, id).Scan(&value.ID, &value.CandidateID, &value.CandidateType,
		&value.CandidateVersion, &value.ConfigurationRef, &model, &value.RegressionRunID, &value.ApprovedBy, &value.ApprovedAt)
	if err != nil {
		return ReleaseCandidate{}, wrapReadError(err, "get release candidate")
	}
	if err := decodeJSON(model, &value.ModelConfiguration); err != nil {
		return ReleaseCandidate{}, err
	}
	return value, nil
}

func (s *MySQLStore) CountExpiredTraces(ctx context.Context, cutoff time.Time) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM campus_business_traces
		WHERE retention_until <= ? AND status IN ('completed', 'failed', 'aborted', 'hitl')`, cutoff).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("%w: count expired traces: %v", ErrUnavailable, err)
	}
	return count, nil
}

func (s *MySQLStore) DeleteExpiredTraces(ctx context.Context, cutoff time.Time, batchSize int) (int, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM campus_business_traces
		WHERE retention_until <= ? AND status IN ('completed', 'failed', 'aborted', 'hitl')
		ORDER BY retention_until, id LIMIT ?`, cutoff, batchSize)
	if err != nil {
		return 0, fmt.Errorf("%w: delete expired traces: %v", ErrUnavailable, err)
	}
	count, err := result.RowsAffected()
	return int(count), err
}

func wrapReadError(err error, operation string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, operation, err)
}

func (s *MySQLStore) CreateReplayCase(ctx context.Context, value ReplayCase) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO campus_replay_cases
		(id, suite_name, source_trace_id, source_feedback_id, status, replay_policy, input_query,
		structured_input, principal_snapshot, session_snapshot, memory_snapshot, as_of, expectations,
		created_at, updated_at) VALUES (?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		value.ID, value.SuiteName, value.SourceTraceID, value.SourceFeedbackID, value.Status, value.Policy,
		value.Query, jsonBytes(value.StructuredInput), jsonBytes(value.Principal), jsonBytes(value.SessionFocus),
		jsonBytes(value.MemorySnapshot), value.AsOf, jsonBytes(value.Expectations), value.CreatedAt, value.UpdatedAt)
	return wrapStoreError(err, "create replay case")
}

func (s *MySQLStore) UpdateReplayStatus(ctx context.Context, id string, status ReplayStatus, at time.Time) error {
	result, err := s.db.ExecContext(ctx, `UPDATE campus_replay_cases SET status = ?, updated_at = ? WHERE id = ?`, status, at, id)
	return wrapUpdateError(result, err, "update replay case")
}

func (s *MySQLStore) ListReplayCases(ctx context.Context, suite string, status ReplayStatus) ([]ReplayCase, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, suite_name, COALESCE(source_trace_id, ''),
		COALESCE(source_feedback_id, ''), status, replay_policy, input_query, structured_input,
		principal_snapshot, session_snapshot, memory_snapshot, as_of, expectations, created_at, updated_at
		FROM campus_replay_cases WHERE suite_name = ? AND (? = '' OR status = ?) ORDER BY id`, suite, status, status)
	if err != nil {
		return nil, fmt.Errorf("%w: list replay cases: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	result := []ReplayCase{}
	for rows.Next() {
		var item ReplayCase
		var structured, principal, focus, memories, expectations []byte
		if err := rows.Scan(&item.ID, &item.SuiteName, &item.SourceTraceID, &item.SourceFeedbackID,
			&item.Status, &item.Policy, &item.Query, &structured, &principal, &focus, &memories,
			&item.AsOf, &expectations, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("%w: scan replay case: %v", ErrUnavailable, err)
		}
		for _, value := range []struct {
			data   []byte
			target any
		}{{structured, &item.StructuredInput},
			{principal, &item.Principal}, {focus, &item.SessionFocus}, {memories, &item.MemorySnapshot},
			{expectations, &item.Expectations}} {
			if err := decodeJSON(value.data, value.target); err != nil {
				return nil, err
			}
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *MySQLStore) CreateRegressionRun(ctx context.Context, value RegressionRun) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO campus_regression_runs
		(id, suite_name, suite_version, baseline_version, candidate_id, candidate_version, model_config,
		policy, status, total_cases, improvements, regressions, unchanged, passed, metric_summary,
		latency_summary, started_at, completed_at) VALUES (?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		value.ID, value.SuiteName, value.SuiteVersion, value.BaselineVersion, value.CandidateID,
		value.CandidateVersion, jsonBytes(value.ModelConfig), jsonBytes(value.Policy), value.Status,
		value.TotalCases, value.Improvements, value.Regressions, value.Unchanged, value.Passed,
		jsonBytes(value.Metrics), jsonBytes(value.Latency), value.StartedAt, value.CompletedAt)
	return wrapStoreError(err, "create regression run")
}

func (s *MySQLStore) SaveRegressionResult(ctx context.Context, value RegressionResult) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO campus_regression_results
		(id, run_id, case_id, comparison, baseline_result, candidate_result, failure_reasons, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, value.ID, value.RunID, value.CaseID, value.Comparison,
		jsonBytes(value.Baseline), jsonBytes(value.Candidate), jsonBytes(value.FailureReasons), value.CreatedAt)
	return wrapStoreError(err, "save regression result")
}

func (s *MySQLStore) CompleteRegressionRun(ctx context.Context, value RegressionRun) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return wrapStoreError(err, "begin regression completion")
	}
	defer tx.Rollback()
	if value.CandidateID != "" {
		var id string
		if err := tx.QueryRowContext(ctx, "SELECT id FROM campus_strategy_candidates WHERE id=? FOR UPDATE", value.CandidateID).Scan(&id); err != nil {
			return wrapReadError(err, "lock regression candidate")
		}
	}
	var status string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM campus_regression_runs WHERE id=? FOR UPDATE", value.ID).Scan(&status); err != nil {
		return wrapReadError(err, "lock regression completion")
	}
	if status != "running" {
		if status == value.Status {
			return tx.Commit()
		}
		return ErrReviewConflict
	}

	result, err := tx.ExecContext(ctx, `UPDATE campus_regression_runs SET status = ?, total_cases = ?,
		improvements = ?, regressions = ?, unchanged = ?, passed = ?, metric_summary = ?, latency_summary = ?,
		completed_at = ? WHERE id = ?`, value.Status, value.TotalCases, value.Improvements, value.Regressions,
		value.Unchanged, value.Passed, jsonBytes(value.Metrics), jsonBytes(value.Latency), value.CompletedAt, value.ID)
	if err := wrapUpdateError(result, err, "complete regression run"); err != nil {
		return err
	}
	if ReleaseEligible(value) && value.CandidateID != "" {
		result, err = tx.ExecContext(ctx, `UPDATE campus_strategy_candidates SET status=?,updated_at=?
			WHERE id=? AND version=? AND status IN ('candidate','review_ready')`,
			CandidateReviewReady, value.CompletedAt, value.CandidateID, value.CandidateVersion)
		if err := wrapUpdateError(result, err, "promote regression candidate"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *MySQLStore) GetRegressionRun(ctx context.Context, id string) (RegressionRun, []RegressionResult, error) {
	var run RegressionRun
	var modelConfig, policy, metrics, latency []byte
	var completed sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT id, suite_name, suite_version, baseline_version,
		COALESCE(candidate_id, ''), candidate_version, model_config, policy, status, total_cases,
		improvements, regressions, unchanged, passed, metric_summary, latency_summary, started_at, completed_at
		FROM campus_regression_runs WHERE id = ?`, id).Scan(&run.ID, &run.SuiteName, &run.SuiteVersion,
		&run.BaselineVersion, &run.CandidateID, &run.CandidateVersion, &modelConfig, &policy, &run.Status,
		&run.TotalCases, &run.Improvements, &run.Regressions, &run.Unchanged, &run.Passed, &metrics,
		&latency, &run.StartedAt, &completed)
	if errors.Is(err, sql.ErrNoRows) {
		return RegressionRun{}, nil, ErrNotFound
	}
	if err != nil {
		return RegressionRun{}, nil, fmt.Errorf("%w: get regression run: %v", ErrUnavailable, err)
	}
	for _, value := range []struct {
		data   []byte
		target any
	}{{modelConfig, &run.ModelConfig}, {policy, &run.Policy},
		{metrics, &run.Metrics}, {latency, &run.Latency}} {
		if err := decodeJSON(value.data, value.target); err != nil {
			return RegressionRun{}, nil, err
		}
	}
	if completed.Valid {
		run.CompletedAt = &completed.Time
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, run_id, case_id, comparison, baseline_result,
		candidate_result, failure_reasons, created_at FROM campus_regression_results WHERE run_id = ? ORDER BY case_id`, id)
	if err != nil {
		return RegressionRun{}, nil, fmt.Errorf("%w: list regression results: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	results := []RegressionResult{}
	for rows.Next() {
		var item RegressionResult
		var baseline, candidate, reasons []byte
		if err := rows.Scan(&item.ID, &item.RunID, &item.CaseID, &item.Comparison, &baseline,
			&candidate, &reasons, &item.CreatedAt); err != nil {
			return RegressionRun{}, nil, fmt.Errorf("%w: scan regression result: %v", ErrUnavailable, err)
		}
		if err := decodeJSON(baseline, &item.Baseline); err != nil {
			return RegressionRun{}, nil, err
		}
		if err := decodeJSON(candidate, &item.Candidate); err != nil {
			return RegressionRun{}, nil, err
		}
		if err := decodeJSON(reasons, &item.FailureReasons); err != nil {
			return RegressionRun{}, nil, err
		}
		results = append(results, item)
	}
	return run, results, rows.Err()
}

func jsonBytes(value any) []byte {
	encoded, _ := json.Marshal(value)
	return encoded
}

func decodeJSON(value []byte, target any) error {
	if len(value) == 0 || string(value) == "null" {
		return nil
	}
	if err := json.Unmarshal(value, target); err != nil {
		return fmt.Errorf("%w: decode learning JSON: %v", ErrUnavailable, err)
	}
	return nil
}

func wrapStoreError(err error, operation string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, operation, err)
}

func wrapUpdateError(result sql.Result, err error, operation string) error {
	if err != nil {
		return wrapStoreError(err, operation)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}
