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
	EffectiveVersion *string         `json:"effective_version"`
	Document         Document        `json:"document"`
	Version          DocumentVersion `json:"version"`
	ChunkCount       int             `json:"chunk_count"`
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

func (s *MySQLStore) ListDocumentVersions(ctx context.Context, documentID string) ([]DocumentVersion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, document_id, version, status, source_filename, source_sha256,
		effective_at, expires_at, supersedes_version_id, created_at, updated_at, activated_at, archived_at
		FROM campus_document_versions WHERE document_id = ? ORDER BY created_at DESC, id DESC`, documentID)
	if err != nil {
		return nil, unavailable("list document versions", err)
	}
	defer rows.Close()
	result := []DocumentVersion{}
	for rows.Next() {
		var v DocumentVersion
		var status string
		var effective, expires, activated, archived sql.NullTime
		var supersedes sql.NullString
		if err := rows.Scan(&v.ID, &v.DocumentID, &v.Version, &status, &v.SourceFilename, &v.SourceSHA256,
			&effective, &expires, &supersedes, &v.CreatedAt, &v.UpdatedAt, &activated, &archived); err != nil {
			return nil, unavailable("scan document version", err)
		}
		v.Status, v.EffectiveAt, v.ExpiresAt = VersionStatus(status), timePointer(effective), timePointer(expires)
		v.ActivatedAt, v.ArchivedAt, v.SupersedesVersionID = timePointer(activated), timePointer(archived), supersedes.String
		result = append(result, v)
	}
	return result, rows.Err()
}

func (s *Service) ListDocumentVersions(ctx context.Context, id string) ([]DocumentVersion, error) {
	store, ok := s.store.(interface {
		ListDocumentVersions(context.Context, string) ([]DocumentVersion, error)
	})
	if !ok {
		return nil, ErrUnavailable
	}
	return store.ListDocumentVersions(ctx, strings.TrimSpace(id))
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
		(SELECT COUNT(*) FROM campus_chunks c WHERE c.version_id = v.id),
        (SELECT a.version FROM campus_document_versions a WHERE a.document_id=d.id AND a.status='active'
         AND (a.effective_at IS NULL OR a.effective_at <= UTC_TIMESTAMP(6))
         AND (a.expires_at IS NULL OR a.expires_at > UTC_TIMESTAMP(6)) LIMIT 1)
	FROM campus_documents d
	JOIN campus_document_versions v ON v.id = (
		SELECT v2.id FROM campus_document_versions v2 WHERE v2.document_id = d.id
		ORDER BY v2.created_at DESC, v2.id DESC LIMIT 1)`

func scanDocumentSummary(row scanner) (DocumentSummary, error) {
	var value DocumentSummary
	var status string
	var effectiveAt, expiresAt, activatedAt, archivedAt sql.NullTime
	var supersedes, effectiveVersion sql.NullString
	err := row.Scan(&value.Document.ID, &value.Document.DepartmentID, &value.Document.Title,
		&value.Document.DocumentType, &value.Document.SourceType, &value.Document.CreatedAt, &value.Document.UpdatedAt,
		&value.Version.ID, &value.Version.DocumentID, &value.Version.Version, &status, &value.Version.SourceFilename,
		&value.Version.SourceSHA256, &effectiveAt, &expiresAt, &supersedes, &value.Version.CreatedAt,
		&value.Version.UpdatedAt, &activatedAt, &archivedAt, &value.ChunkCount, &effectiveVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return DocumentSummary{}, ErrNotFound
	}
	if err != nil {
		return DocumentSummary{}, unavailable("scan document summary", err)
	}
	if effectiveVersion.Valid {
		value.EffectiveVersion = &effectiveVersion.String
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
