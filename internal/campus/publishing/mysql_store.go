package publishing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type MySQLStore struct {
	db *sql.DB
}

func NewMySQLStore(db *sql.DB) (*MySQLStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: MySQL database is required", ErrInvalidArgument)
	}
	return &MySQLStore{db: db}, nil
}

func (s *MySQLStore) Claim(
	ctx context.Context,
	now time.Time,
	limit int,
	maxAttempts int,
	lease time.Duration,
) ([]fact.OutboxEvent, error) {
	if now.IsZero() || limit <= 0 || maxAttempts <= 0 || lease <= 0 {
		return nil, fmt.Errorf("%w: invalid outbox claim options", ErrInvalidArgument)
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, unavailable("begin outbox claim", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE campus_outbox_events
		SET status = ?, last_error = ?
		WHERE event_type = ?
			AND status IN (?, ?)
			AND available_at <= ?
			AND attempts >= ?`,
		fact.OutboxFailed,
		"relay attempts exhausted",
		fact.OutboxEventDocumentVersionIndexRequested,
		fact.OutboxPending,
		fact.OutboxProcessing,
		now,
		maxAttempts,
	); err != nil {
		return nil, unavailable("fail exhausted outbox events", err)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, aggregate_type, aggregate_id, event_type, payload, status,
			attempts, created_at, available_at, processed_at, last_error
		FROM campus_outbox_events
		WHERE event_type = ?
			AND status IN (?, ?)
			AND available_at <= ?
			AND attempts < ?
		ORDER BY available_at, created_at, id
		LIMIT ?
		FOR UPDATE SKIP LOCKED`,
		fact.OutboxEventDocumentVersionIndexRequested,
		fact.OutboxPending,
		fact.OutboxProcessing,
		now,
		maxAttempts,
		limit,
	)
	if err != nil {
		return nil, unavailable("select outbox claim", err)
	}
	events := make([]fact.OutboxEvent, 0, limit)
	for rows.Next() {
		event, err := scanOutboxEvent(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Close(); err != nil {
		return nil, unavailable("close outbox claim rows", err)
	}
	if err := rows.Err(); err != nil {
		return nil, unavailable("iterate outbox claim", err)
	}

	leaseUntil := now.Add(lease)
	for index := range events {
		result, err := tx.ExecContext(ctx, `
			UPDATE campus_outbox_events
			SET status = ?, attempts = attempts + 1, available_at = ?, last_error = ''
			WHERE id = ? AND status = ? AND attempts = ?`,
			fact.OutboxProcessing,
			leaseUntil,
			events[index].ID,
			events[index].Status,
			events[index].Attempts,
		)
		if err != nil {
			return nil, unavailable("claim outbox event", err)
		}
		affected, err := result.RowsAffected()
		if err != nil || affected != 1 {
			return nil, fmt.Errorf("%w: outbox event %s changed during claim", ErrUnavailable, events[index].ID)
		}
		events[index].Status = fact.OutboxProcessing
		events[index].Attempts++
		events[index].AvailableAt = leaseUntil
	}
	if err := tx.Commit(); err != nil {
		return nil, unavailable("commit outbox claim", err)
	}
	return events, nil
}

func (s *MySQLStore) Retry(ctx context.Context, eventID string, availableAt time.Time, message string) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE campus_outbox_events
		SET status = ?, available_at = ?, last_error = ?
		WHERE id = ? AND status = ?`,
		fact.OutboxPending, availableAt, truncateError(message), eventID, fact.OutboxProcessing,
	)
	return requireAffected(result, err, "retry outbox event")
}

func (s *MySQLStore) MarkProcessed(ctx context.Context, eventID string, processedAt time.Time) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE campus_outbox_events
		SET status = ?, processed_at = ?, last_error = ''
		WHERE id = ? AND status <> ?`,
		fact.OutboxProcessed, processedAt, eventID, fact.OutboxProcessed,
	)
	if err != nil {
		return unavailable("mark outbox processed", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return unavailable("inspect processed outbox update", err)
	}
	if affected == 0 {
		var status fact.OutboxStatus
		if err := s.db.QueryRowContext(ctx, `SELECT status FROM campus_outbox_events WHERE id = ?`, eventID).Scan(&status); err != nil {
			return unavailable("read processed outbox status", err)
		}
		if status != fact.OutboxProcessed {
			return fmt.Errorf("%w: outbox event %s was not processed", ErrUnavailable, eventID)
		}
	}
	return nil
}

func (s *MySQLStore) MarkFailed(ctx context.Context, eventID, message string) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE campus_outbox_events
		SET status = ?, last_error = ?
		WHERE id = ? AND status <> ?`,
		fact.OutboxFailed, truncateError(message), eventID, fact.OutboxProcessed,
	)
	if err != nil {
		return unavailable("mark outbox failed", err)
	}
	_, err = result.RowsAffected()
	return err
}

func (s *MySQLStore) CountByStatus(ctx context.Context) (map[fact.OutboxStatus]int64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT status, COUNT(*)
		FROM campus_outbox_events
		WHERE event_type = ?
		GROUP BY status`, fact.OutboxEventDocumentVersionIndexRequested)
	if err != nil {
		return nil, unavailable("count outbox status", err)
	}
	defer rows.Close()
	counts := make(map[fact.OutboxStatus]int64)
	for rows.Next() {
		var status fact.OutboxStatus
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			return nil, unavailable("scan outbox status count", err)
		}
		counts[status] = count
	}
	return counts, rows.Err()
}

func (s *MySQLStore) LoadVersion(ctx context.Context, versionID string) (VersionSnapshot, error) {
	var snapshot VersionSnapshot
	var status string
	var effectiveAt, expiresAt, activatedAt, archivedAt sql.NullTime
	var supersedes sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT
			d.id, d.department_id, d.title, d.document_type, d.source_type, d.created_at, d.updated_at,
			v.id, v.document_id, v.version, v.status, v.source_filename, v.source_sha256,
			v.effective_at, v.expires_at, v.supersedes_version_id,
			v.created_at, v.updated_at, v.activated_at, v.archived_at
		FROM campus_document_versions v
		JOIN campus_documents d ON d.id = v.document_id
		WHERE v.id = ?`, versionID).Scan(
		&snapshot.Document.ID,
		&snapshot.Document.DepartmentID,
		&snapshot.Document.Title,
		&snapshot.Document.DocumentType,
		&snapshot.Document.SourceType,
		&snapshot.Document.CreatedAt,
		&snapshot.Document.UpdatedAt,
		&snapshot.Version.ID,
		&snapshot.Version.DocumentID,
		&snapshot.Version.Version,
		&status,
		&snapshot.Version.SourceFilename,
		&snapshot.Version.SourceSHA256,
		&effectiveAt,
		&expiresAt,
		&supersedes,
		&snapshot.Version.CreatedAt,
		&snapshot.Version.UpdatedAt,
		&activatedAt,
		&archivedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return VersionSnapshot{}, fact.ErrNotFound
	}
	if err != nil {
		return VersionSnapshot{}, unavailable("load document version", err)
	}
	snapshot.Version.Status = fact.VersionStatus(status)
	snapshot.Version.EffectiveAt = nullableTime(effectiveAt)
	snapshot.Version.ExpiresAt = nullableTime(expiresAt)
	snapshot.Version.SupersedesVersionID = supersedes.String
	snapshot.Version.ActivatedAt = nullableTime(activatedAt)
	snapshot.Version.ArchivedAt = nullableTime(archivedAt)

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, document_id, version_id, department_id, chunk_index, title, content,
			section_path, page_start, page_end, content_hash, char_count, metadata, created_at
		FROM campus_chunks
		WHERE version_id = ? AND document_id = ?
		ORDER BY chunk_index, id`, versionID, snapshot.Document.ID)
	if err != nil {
		return VersionSnapshot{}, unavailable("load version chunks", err)
	}
	defer rows.Close()
	for rows.Next() {
		var chunk fact.Chunk
		var sectionPath, metadata []byte
		var pageStart, pageEnd sql.NullInt64
		if err := rows.Scan(
			&chunk.ID, &chunk.DocumentID, &chunk.VersionID, &chunk.DepartmentID,
			&chunk.ChunkIndex, &chunk.Title, &chunk.Content, &sectionPath,
			&pageStart, &pageEnd, &chunk.ContentHash, &chunk.CharCount, &metadata, &chunk.CreatedAt,
		); err != nil {
			return VersionSnapshot{}, unavailable("scan version chunk", err)
		}
		if err := json.Unmarshal(sectionPath, &chunk.SectionPath); err != nil {
			return VersionSnapshot{}, unavailable("decode chunk section path", err)
		}
		if err := json.Unmarshal(metadata, &chunk.Metadata); err != nil {
			return VersionSnapshot{}, unavailable("decode chunk metadata", err)
		}
		chunk.PageStart = nullableInt(pageStart)
		chunk.PageEnd = nullableInt(pageEnd)
		snapshot.Chunks = append(snapshot.Chunks, chunk)
	}
	if err := rows.Err(); err != nil {
		return VersionSnapshot{}, unavailable("iterate version chunks", err)
	}
	if len(snapshot.Chunks) == 0 {
		return VersionSnapshot{}, fmt.Errorf("%w: version %s has no chunks", ErrIndexValidation, versionID)
	}
	return snapshot, nil
}

// ListCurrentRebuildTargets returns only active versions that are effective at
// asOf and have not expired. The caller can then rebuild them through Rebuilder
// without changing Fact Plane state.
func (s *MySQLStore) ListCurrentRebuildTargets(ctx context.Context, asOf time.Time) ([]RebuildTarget, error) {
	if asOf.IsZero() {
		return nil, fmt.Errorf("%w: rebuild as-of time is required", ErrInvalidArgument)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT v.id, v.document_id, COUNT(c.id)
		FROM campus_document_versions v
		JOIN campus_chunks c ON c.version_id = v.id AND c.document_id = v.document_id
		WHERE v.status = ?
			AND (v.effective_at IS NULL OR v.effective_at <= ?)
			AND (v.expires_at IS NULL OR v.expires_at > ?)
		GROUP BY v.id, v.document_id
		ORDER BY v.id`, fact.VersionActive, asOf, asOf)
	if err != nil {
		return nil, unavailable("list current rebuild targets", err)
	}
	defer rows.Close()
	targets := make([]RebuildTarget, 0)
	for rows.Next() {
		var target RebuildTarget
		if err := rows.Scan(&target.VersionID, &target.DocumentID, &target.ChunkCount); err != nil {
			return nil, unavailable("scan current rebuild target", err)
		}
		if target.VersionID == "" || target.DocumentID == "" || target.ChunkCount <= 0 {
			return nil, fmt.Errorf("%w: invalid current rebuild target", ErrIndexValidation)
		}
		targets = append(targets, target)
	}
	if err := rows.Err(); err != nil {
		return nil, unavailable("iterate current rebuild targets", err)
	}
	return targets, nil
}

type rowScanner interface {
	Scan(...any) error
}

func scanOutboxEvent(row rowScanner) (fact.OutboxEvent, error) {
	var event fact.OutboxEvent
	var payload []byte
	var status string
	var processedAt sql.NullTime
	if err := row.Scan(
		&event.ID, &event.AggregateType, &event.AggregateID, &event.EventType,
		&payload, &status, &event.Attempts, &event.CreatedAt, &event.AvailableAt,
		&processedAt, &event.LastError,
	); err != nil {
		return fact.OutboxEvent{}, unavailable("scan outbox event", err)
	}
	event.Payload = json.RawMessage(payload)
	event.Status = fact.OutboxStatus(status)
	event.ProcessedAt = nullableTime(processedAt)
	return event, nil
}

func requireAffected(result sql.Result, err error, operation string) error {
	if err != nil {
		return unavailable(operation, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return unavailable("inspect "+operation, err)
	}
	if affected != 1 {
		return fmt.Errorf("%w: %s affected %d rows", ErrUnavailable, operation, affected)
	}
	return nil
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	return &value.Time
}

func nullableInt(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	converted := int(value.Int64)
	return &converted
}

func truncateError(value string) string {
	const maximum = 4096
	if len(value) > maximum {
		return value[:maximum]
	}
	return value
}

func unavailable(operation string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, operation, err)
}

var _ OutboxStore = (*MySQLStore)(nil)
var _ FactLoader = (*MySQLStore)(nil)
