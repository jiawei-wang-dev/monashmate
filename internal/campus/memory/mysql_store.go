package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type MySQLStore struct{ db *sql.DB }

func NewMySQLStore(db *sql.DB) (*MySQLStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database is required", ErrInvalidArgument)
	}
	return &MySQLStore{db: db}, nil
}

func (s *MySQLStore) Save(ctx context.Context, value Record) error {
	provenance, _ := json.Marshal(value.Provenance)
	metadata, _ := json.Marshal(value.Metadata)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO campus_memories (
			id, memory_type, user_id, scope_type, department_id, memory_key, content,
			provenance_type, provenance, source_refs, metadata, importance, confidence, occurred_at, created_at, updated_at
		) VALUES (?, ?, NULLIF(?, ''), ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE content = VALUES(content), provenance_type = VALUES(provenance_type),
			provenance = VALUES(provenance), source_refs = VALUES(source_refs), importance = VALUES(importance), confidence = VALUES(confidence),
			metadata = VALUES(metadata), occurred_at = VALUES(occurred_at), updated_at = VALUES(updated_at)`,
		value.ID, value.Type, value.UserID, value.Scope, value.DepartmentID, value.Key, value.Content,
		value.Provenance.Type, provenance, mustJSON(value.Provenance.SourceRefs), metadata, value.Importance, value.Confidence,
		value.OccurredAt, value.CreatedAt, value.UpdatedAt)
	if err != nil {
		return fmt.Errorf("%w: save memory: %v", ErrUnavailable, err)
	}
	return nil
}

func (s *MySQLStore) Get(ctx context.Context, id string) (Record, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, memory_type, COALESCE(user_id, ''), scope_type, COALESCE(department_id, ''),
		COALESCE(memory_key, ''), content, provenance, metadata, importance, confidence, occurred_at, created_at, updated_at
		FROM campus_memories WHERE id = ?`, id)
	value, err := scanRecord(row.Scan)
	if err == sql.ErrNoRows {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, fmt.Errorf("%w: get memory: %v", ErrUnavailable, err)
	}
	return value, nil
}

func (s *MySQLStore) Delete(ctx context.Context, id, userID string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM campus_memories WHERE id = ? AND user_id = ? AND memory_type = 'user'`, id, userID)
	if err != nil {
		return fmt.Errorf("%w: delete memory: %v", ErrUnavailable, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: delete memory result: %v", ErrUnavailable, err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *MySQLStore) List(ctx context.Context, kind Type, userID string, departments []string, limit int) ([]Record, error) {
	var builder strings.Builder
	builder.WriteString(`SELECT id, memory_type, COALESCE(user_id, ''), scope_type, COALESCE(department_id, ''),
		COALESCE(memory_key, ''), content, provenance, metadata, importance, confidence, occurred_at, created_at, updated_at
		FROM campus_memories WHERE memory_type = ?`)
	args := []any{kind}
	if kind == TypeOrganization {
		builder.WriteString(" AND (scope_type = 'global'")
		if len(departments) > 0 {
			builder.WriteString(" OR (scope_type = 'department' AND department_id IN (" + placeholders(len(departments)) + "))")
			for _, department := range departments {
				args = append(args, department)
			}
		}
		builder.WriteString(")")
	} else {
		builder.WriteString(" AND user_id = ?")
		args = append(args, userID)
	}
	builder.WriteString(" ORDER BY COALESCE(occurred_at, updated_at) DESC, importance DESC, id ASC LIMIT ?")
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, builder.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("%w: list memories: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	result := make([]Record, 0, limit)
	for rows.Next() {
		var value Record
		var provenance, metadata []byte
		var occurred sql.NullTime
		if err := rows.Scan(&value.ID, &value.Type, &value.UserID, &value.Scope, &value.DepartmentID, &value.Key,
			&value.Content, &provenance, &metadata, &value.Importance, &value.Confidence, &occurred, &value.CreatedAt, &value.UpdatedAt); err != nil {
			return nil, fmt.Errorf("%w: scan memory: %v", ErrUnavailable, err)
		}
		if err := json.Unmarshal(provenance, &value.Provenance); err != nil {
			return nil, fmt.Errorf("%w: decode provenance", ErrUnavailable)
		}
		if err := json.Unmarshal(metadata, &value.Metadata); err != nil {
			return nil, fmt.Errorf("%w: decode metadata", ErrUnavailable)
		}
		if occurred.Valid {
			value.OccurredAt = &occurred.Time
		}
		result = append(result, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: read memories: %v", ErrUnavailable, err)
	}
	return result, nil
}

func mustJSON(value any) []byte {
	encoded, _ := json.Marshal(value)
	return encoded
}

func scanRecord(scan func(...any) error) (Record, error) {
	var value Record
	var provenance, metadata []byte
	var occurred sql.NullTime
	if err := scan(&value.ID, &value.Type, &value.UserID, &value.Scope, &value.DepartmentID, &value.Key,
		&value.Content, &provenance, &metadata, &value.Importance, &value.Confidence, &occurred, &value.CreatedAt, &value.UpdatedAt); err != nil {
		return Record{}, err
	}
	if err := json.Unmarshal(provenance, &value.Provenance); err != nil {
		return Record{}, err
	}
	if err := json.Unmarshal(metadata, &value.Metadata); err != nil {
		return Record{}, err
	}
	if occurred.Valid {
		value.OccurredAt = &occurred.Time
	}
	return value, nil
}

func placeholders(count int) string {
	return strings.TrimSuffix(strings.Repeat("?,", count), ",")
}

func departmentStrings(values []fact.DepartmentID) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, string(value))
	}
	return result
}

var _ Store = (*MySQLStore)(nil)
