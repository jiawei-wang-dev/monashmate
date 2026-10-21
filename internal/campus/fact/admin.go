package fact

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type DocumentSummary struct {
	Document   Document        `json:"document"`
	Version    DocumentVersion `json:"version"`
	ChunkCount int             `json:"chunk_count"`
}

type IngestionJob struct {
	ID         string       `json:"id"`
	VersionID  string       `json:"version_id"`
	DocumentID string       `json:"document_id"`
	Status     OutboxStatus `json:"status"`
	LastError  string       `json:"last_error,omitempty"`
	CreatedAt  time.Time    `json:"created_at"`
}

type AdminStore interface {
	ListDocumentSummaries(context.Context, []DepartmentID, VersionStatus) ([]DocumentSummary, error)
	GetDocumentSummary(context.Context, string) (DocumentSummary, error)
	GetIngestionJob(context.Context, string) (IngestionJob, error)
}

func (s *MySQLStore) ListDocumentSummaries(ctx context.Context, departments []DepartmentID, status VersionStatus) ([]DocumentSummary, error) {
	if len(departments) == 0 {
		return []DocumentSummary{}, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(departments)), ",")
	query := documentSummarySelect + ` WHERE d.department_id IN (` + placeholders + `)`
	arguments := make([]any, 0, len(departments)+1)
	for _, department := range departments {
		arguments = append(arguments, department)
	}
	if status != "" {
		if !status.Valid() {
			return nil, ErrInvalidArgument
		}
		query += ` AND v.status = ?`
		arguments = append(arguments, status)
	}
	query += ` ORDER BY d.updated_at DESC, d.id`
	rows, err := s.db.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, unavailable("list document summaries", err)
	}
	defer rows.Close()
	values := []DocumentSummary{}
	for rows.Next() {
		value, scanErr := scanDocumentSummary(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *MySQLStore) GetDocumentSummary(ctx context.Context, id string) (DocumentSummary, error) {
	return scanDocumentSummary(s.db.QueryRowContext(ctx, documentSummarySelect+` WHERE d.id = ?`, id))
}

func (s *MySQLStore) GetIngestionJob(ctx context.Context, id string) (IngestionJob, error) {
	var value IngestionJob
	var status string
	err := s.db.QueryRowContext(ctx, `SELECT o.id, o.aggregate_id, v.document_id, o.status, o.last_error, o.created_at
		FROM campus_outbox_events o JOIN campus_document_versions v ON v.id = o.aggregate_id
		WHERE o.id = ? AND o.event_type = ?`, id, OutboxEventDocumentVersionIndexRequested).Scan(
		&value.ID, &value.VersionID, &value.DocumentID, &status, &value.LastError, &value.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return IngestionJob{}, ErrNotFound
	}
	if err != nil {
		return IngestionJob{}, unavailable("get ingestion job", err)
	}
	value.Status = OutboxStatus(status)
	return value, nil
}

const documentSummarySelect = `
	SELECT d.id, d.department_id, d.title, d.document_type, d.source_type, d.created_at, d.updated_at,
		v.id, v.document_id, v.version, v.status, v.source_filename, v.source_sha256,
		v.effective_at, v.expires_at, v.supersedes_version_id, v.created_at, v.updated_at,
		v.activated_at, v.archived_at,
		(SELECT COUNT(*) FROM campus_chunks c WHERE c.version_id = v.id)
	FROM campus_documents d
	JOIN campus_document_versions v ON v.id = (
		SELECT v2.id FROM campus_document_versions v2 WHERE v2.document_id = d.id
		ORDER BY v2.created_at DESC, v2.id DESC LIMIT 1)`

func scanDocumentSummary(row scanner) (DocumentSummary, error) {
	var value DocumentSummary
	var status string
	var effectiveAt, expiresAt, activatedAt, archivedAt sql.NullTime
	var supersedes sql.NullString
	err := row.Scan(&value.Document.ID, &value.Document.DepartmentID, &value.Document.Title,
		&value.Document.DocumentType, &value.Document.SourceType, &value.Document.CreatedAt, &value.Document.UpdatedAt,
		&value.Version.ID, &value.Version.DocumentID, &value.Version.Version, &status, &value.Version.SourceFilename,
		&value.Version.SourceSHA256, &effectiveAt, &expiresAt, &supersedes, &value.Version.CreatedAt,
		&value.Version.UpdatedAt, &activatedAt, &archivedAt, &value.ChunkCount)
	if errors.Is(err, sql.ErrNoRows) {
		return DocumentSummary{}, ErrNotFound
	}
	if err != nil {
		return DocumentSummary{}, unavailable("scan document summary", err)
	}
	value.Version.Status = VersionStatus(status)
	value.Version.EffectiveAt, value.Version.ExpiresAt = timePointer(effectiveAt), timePointer(expiresAt)
	value.Version.ActivatedAt, value.Version.ArchivedAt = timePointer(activatedAt), timePointer(archivedAt)
	value.Version.SupersedesVersionID = supersedes.String
	return value, nil
}

func (s *Service) ListDocumentSummaries(ctx context.Context, departments []DepartmentID, status VersionStatus) ([]DocumentSummary, error) {
	store, ok := s.store.(AdminStore)
	if !ok {
		return nil, fmt.Errorf("%w: document admin store unavailable", ErrUnavailable)
	}
	return store.ListDocumentSummaries(ctx, departments, status)
}

func (s *Service) GetDocumentSummary(ctx context.Context, id string) (DocumentSummary, error) {
	store, ok := s.store.(AdminStore)
	if !ok {
		return DocumentSummary{}, fmt.Errorf("%w: document admin store unavailable", ErrUnavailable)
	}
	return store.GetDocumentSummary(ctx, strings.TrimSpace(id))
}

func (s *Service) GetIngestionJob(ctx context.Context, id string) (IngestionJob, error) {
	store, ok := s.store.(AdminStore)
	if !ok {
		return IngestionJob{}, fmt.Errorf("%w: document admin store unavailable", ErrUnavailable)
	}
	return store.GetIngestionJob(ctx, strings.TrimSpace(id))
}

func (s *Service) ArchiveActiveVersion(ctx context.Context, documentID string) error {
	now := s.now().UTC()
	return s.store.WithTransaction(ctx, func(transaction Transaction) error {
		if _, err := transaction.LockDocument(ctx, strings.TrimSpace(documentID)); err != nil {
			return err
		}
		active, err := transaction.FindActiveVersionForUpdate(ctx, strings.TrimSpace(documentID))
		if err != nil {
			return err
		}
		return transaction.UpdateVersionStatus(ctx, active.ID, VersionActive, VersionArchived,
			VersionTimeUpdate{UpdatedAt: now, ArchivedAt: &now})
	})
}

var _ AdminStore = (*MySQLStore)(nil)
