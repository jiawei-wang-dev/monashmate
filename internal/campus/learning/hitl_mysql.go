package learning

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func (s *MySQLStore) CreateHITLCase(ctx context.Context, value HITLCase) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO campus_hitl_cases
		(id, trace_id, session_id, user_id, reason, department_ids, evidence_ids, missing_requirements,
		 conflict_summary, status, reviewer_id, created_at, reviewed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, NULL)`, value.ID, value.TraceID, value.SessionID,
		value.UserID, value.Reason, jsonBytes(value.DepartmentIDs), jsonBytes(value.EvidenceIDs),
		jsonBytes(value.MissingRequirements), value.ConflictSummary, value.Status, value.CreatedAt)
	if err != nil {
		return fmt.Errorf("%w: create HITL case: %v", ErrUnavailable, err)
	}
	return nil
}

func (s *MySQLStore) GetHITLCase(ctx context.Context, id string) (HITLCase, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, trace_id, session_id, user_id, reason, department_ids,
		evidence_ids, missing_requirements, conflict_summary, status, COALESCE(reviewer_id, ''), created_at,
		reviewed_at FROM campus_hitl_cases WHERE id = ?`, id)
	return scanHITLCase(row)
}

func (s *MySQLStore) ListHITLCases(ctx context.Context, status HITLStatus, limit int) ([]HITLCase, error) {
	query := `SELECT id, trace_id, session_id, user_id, reason, department_ids, evidence_ids,
		missing_requirements, conflict_summary, status, COALESCE(reviewer_id, ''), created_at, reviewed_at
		FROM campus_hitl_cases`
	args := []any{}
	if status != "" {
		query += ` WHERE status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%w: list HITL cases: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	values := make([]HITLCase, 0)
	for rows.Next() {
		value, scanErr := scanHITLCase(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: list HITL cases: %v", ErrUnavailable, err)
	}
	return values, nil
}

func (s *MySQLStore) TransitionHITLCase(ctx context.Context, id string, target HITLStatus, allowed []HITLStatus,
	reviewerID string, reviewedAt time.Time) error {
	if len(allowed) == 0 {
		return ErrInvalidArgument
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(allowed)), ",")
	args := []any{target, reviewerID, reviewedAt, id}
	for _, status := range allowed {
		args = append(args, status)
	}
	result, err := s.db.ExecContext(ctx, `UPDATE campus_hitl_cases SET status = ?, reviewer_id = ?, reviewed_at = ?
		WHERE id = ? AND status IN (`+placeholders+`)`, args...)
	if err != nil {
		return fmt.Errorf("%w: transition HITL case: %v", ErrUnavailable, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: inspect HITL transition: %v", ErrUnavailable, err)
	}
	if affected == 1 {
		return nil
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM campus_hitl_cases WHERE id = ?`, id).Scan(&count); err != nil {
		return fmt.Errorf("%w: inspect HITL case: %v", ErrUnavailable, err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return ErrHITLConflict
}

type hitlScanner interface{ Scan(...any) error }

func scanHITLCase(scanner hitlScanner) (HITLCase, error) {
	var value HITLCase
	var departments, evidenceIDs, missing []byte
	var reviewed sql.NullTime
	if err := scanner.Scan(&value.ID, &value.TraceID, &value.SessionID, &value.UserID, &value.Reason,
		&departments, &evidenceIDs, &missing, &value.ConflictSummary, &value.Status, &value.ReviewerID,
		&value.CreatedAt, &reviewed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return HITLCase{}, ErrNotFound
		}
		return HITLCase{}, fmt.Errorf("%w: scan HITL case: %v", ErrUnavailable, err)
	}
	if err := json.Unmarshal(departments, &value.DepartmentIDs); err != nil {
		return HITLCase{}, fmt.Errorf("%w: decode HITL departments", ErrUnavailable)
	}
	if err := json.Unmarshal(evidenceIDs, &value.EvidenceIDs); err != nil {
		return HITLCase{}, fmt.Errorf("%w: decode HITL evidence", ErrUnavailable)
	}
	if err := json.Unmarshal(missing, &value.MissingRequirements); err != nil {
		return HITLCase{}, fmt.Errorf("%w: decode HITL requirements", ErrUnavailable)
	}
	if reviewed.Valid {
		value.ReviewedAt = &reviewed.Time
	}
	if value.DepartmentIDs == nil {
		value.DepartmentIDs = []fact.DepartmentID{}
	}
	if value.EvidenceIDs == nil {
		value.EvidenceIDs = []evidence.EvidenceID{}
	}
	if value.MissingRequirements == nil {
		value.MissingRequirements = []string{}
	}
	return value, nil
}
