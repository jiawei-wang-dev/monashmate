package fact

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
)

type MySQLStore struct {
	db *sql.DB
}

func NewMySQLStore(db *sql.DB) (*MySQLStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database is required", ErrInvalidArgument)
	}
	return &MySQLStore{db: db}, nil
}

func (s *MySQLStore) WithTransaction(ctx context.Context, operation func(Transaction) error) error {
	if operation == nil {
		return fmt.Errorf("%w: transaction operation is required", ErrInvalidArgument)
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("%w: begin transaction: %v", ErrUnavailable, err)
	}
	transaction := &mysqlTransaction{tx: tx}
	if err := operation(transaction); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("rollback campus fact transaction: %w", rollbackErr))
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit transaction: %v", ErrUnavailable, err)
	}
	return nil
}

func (s *MySQLStore) ListDepartments(ctx context.Context) ([]Department, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, category, created_at, updated_at
		FROM campus_departments
		ORDER BY id`)
	if err != nil {
		return nil, unavailable("list departments", err)
	}
	defer rows.Close()
	departments := make([]Department, 0)
	for rows.Next() {
		department, err := scanDepartment(rows)
		if err != nil {
			return nil, err
		}
		departments = append(departments, department)
	}
	if err := rows.Err(); err != nil {
		return nil, unavailable("iterate departments", err)
	}
	return departments, nil
}

func (s *MySQLStore) GetDepartment(ctx context.Context, id DepartmentID) (Department, error) {
	return getDepartment(ctx, s.db, id, false)
}

func (s *MySQLStore) CreateDepartment(ctx context.Context, department Department) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO campus_departments (id, name, category, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)`,
		department.ID,
		department.Name,
		department.Category,
		department.CreatedAt,
		department.UpdatedAt,
	)
	if err != nil {
		return mapWriteError("create department", err)
	}
	return nil
}

func (s *MySQLStore) GetDocument(ctx context.Context, id string) (Document, error) {
	return getDocument(ctx, s.db, id, false)
}

func (s *MySQLStore) GetVersion(ctx context.Context, id string) (DocumentVersion, error) {
	return getVersion(ctx, s.db, id, false)
}

func (s *MySQLStore) ValidateChunks(
	ctx context.Context,
	chunkIDs []string,
	scope ValidationScope,
) (map[string]ValidatedChunk, error) {
	if len(chunkIDs) == 0 {
		return map[string]ValidatedChunk{}, nil
	}
	statement, arguments := buildValidateChunksQuery(chunkIDs, scope)
	rows, err := s.db.QueryContext(ctx, statement, arguments...)
	if err != nil {
		return nil, unavailable("validate chunks", err)
	}
	defer rows.Close()
	validated := make(map[string]ValidatedChunk, len(chunkIDs))
	for rows.Next() {
		value, err := scanValidatedChunk(rows)
		if err != nil {
			return nil, err
		}
		validated[value.Chunk.ID] = value
	}
	if err := rows.Err(); err != nil {
		return nil, unavailable("iterate validated chunks", err)
	}
	return validated, nil
}

type mysqlTransaction struct {
	tx *sql.Tx
}

func (t *mysqlTransaction) CreateDocument(ctx context.Context, document Document) error {
	_, err := t.tx.ExecContext(ctx, `
		INSERT INTO campus_documents (
			id, department_id, title, document_type, source_type, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		document.ID,
		document.DepartmentID,
		document.Title,
		document.DocumentType,
		document.SourceType,
		document.CreatedAt,
		document.UpdatedAt,
	)
	if err != nil {
		return mapWriteError("create document", err)
	}
	return nil
}

func (t *mysqlTransaction) GetDocument(ctx context.Context, id string) (Document, error) {
	return getDocument(ctx, t.tx, id, false)
}

func (t *mysqlTransaction) LockDocument(ctx context.Context, id string) (Document, error) {
	return getDocument(ctx, t.tx, id, true)
}

func (t *mysqlTransaction) CreateVersion(ctx context.Context, version DocumentVersion) error {
	_, err := t.tx.ExecContext(ctx, `
		INSERT INTO campus_document_versions (
			id, document_id, version, status, source_filename, source_sha256,
			effective_at, expires_at, supersedes_version_id,
			created_at, updated_at, activated_at, archived_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		version.ID,
		version.DocumentID,
		version.Version,
		version.Status,
		version.SourceFilename,
		version.SourceSHA256,
		nullTime(version.EffectiveAt),
		nullTime(version.ExpiresAt),
		nullString(version.SupersedesVersionID),
		version.CreatedAt,
		version.UpdatedAt,
		nullTime(version.ActivatedAt),
		nullTime(version.ArchivedAt),
	)
	if err != nil {
		var mysqlError *mysqldriver.MySQLError
		if errors.As(err, &mysqlError) && mysqlError.Number == 1062 && strings.Contains(mysqlError.Message, "uk_campus_version_document_hash") {
			return ErrDuplicateSourceHash
		}
		return mapWriteError("create document version", err)
	}
	return nil
}

func (t *mysqlTransaction) GetVersionForUpdate(ctx context.Context, id string) (DocumentVersion, error) {
	return getVersion(ctx, t.tx, id, true)
}

func (t *mysqlTransaction) FindVersionBySourceHash(
	ctx context.Context,
	documentID string,
	sourceSHA256 string,
) (DocumentVersion, error) {
	row := t.tx.QueryRowContext(ctx, versionSelect+`
		WHERE document_id = ? AND source_sha256 = ?
		LIMIT 1 FOR UPDATE`, documentID, sourceSHA256)
	return scanVersion(row)
}

func (t *mysqlTransaction) FindActiveVersionForUpdate(
	ctx context.Context,
	documentID string,
) (DocumentVersion, error) {
	rows, err := t.tx.QueryContext(ctx, versionSelect+`
		WHERE document_id = ? AND status = ?
		ORDER BY created_at DESC, id DESC
		LIMIT 2 FOR UPDATE`, documentID, VersionActive)
	if err != nil {
		return DocumentVersion{}, unavailable("find active version", err)
	}
	defer rows.Close()
	versions := make([]DocumentVersion, 0, 2)
	for rows.Next() {
		version, err := scanVersion(rows)
		if err != nil {
			return DocumentVersion{}, err
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		return DocumentVersion{}, unavailable("iterate active versions", err)
	}
	if len(versions) == 0 {
		return DocumentVersion{}, ErrNotFound
	}
	if len(versions) > 1 {
		return DocumentVersion{}, fmt.Errorf("%w: document has multiple active versions", ErrConflict)
	}
	return versions[0], nil
}

func (t *mysqlTransaction) UpdateVersionStatus(
	ctx context.Context,
	versionID string,
	expected VersionStatus,
	next VersionStatus,
	times VersionTimeUpdate,
) error {
	if !CanTransitionVersion(expected, next) {
		return fmt.Errorf("%w: invalid version transition %s -> %s", ErrInvalidArgument, expected, next)
	}
	if times.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: version update time is required", ErrInvalidArgument)
	}
	result, err := t.tx.ExecContext(ctx, `
		UPDATE campus_document_versions
		SET status = ?, updated_at = ?,
			activated_at = COALESCE(?, activated_at),
			archived_at = COALESCE(?, archived_at)
		WHERE id = ? AND status = ?`,
		next,
		times.UpdatedAt,
		nullTime(times.ActivatedAt),
		nullTime(times.ArchivedAt),
		versionID,
		expected,
	)
	if err != nil {
		return mapWriteError("update version status", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return unavailable("inspect version status update", err)
	}
	if affected != 1 {
		return fmt.Errorf("%w: version status changed concurrently", ErrConflict)
	}
	return nil
}

func (t *mysqlTransaction) InsertChunks(ctx context.Context, chunks []Chunk) error {
	if len(chunks) == 0 {
		return nil
	}
	var statement strings.Builder
	statement.WriteString(`INSERT INTO campus_chunks (
		id, document_id, version_id, department_id, chunk_index, title, content,
		section_path, page_start, page_end, content_hash, char_count, metadata, created_at
	) VALUES `)
	arguments := make([]any, 0, len(chunks)*14)
	for index, chunk := range chunks {
		if index > 0 {
			statement.WriteString(",")
		}
		statement.WriteString("(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")
		sectionPath, err := json.Marshal(chunk.SectionPath)
		if err != nil {
			return fmt.Errorf("%w: encode chunk section path: %v", ErrInvalidArgument, err)
		}
		metadata, err := json.Marshal(chunk.Metadata)
		if err != nil {
			return fmt.Errorf("%w: encode chunk metadata: %v", ErrInvalidArgument, err)
		}
		arguments = append(arguments,
			chunk.ID, chunk.DocumentID, chunk.VersionID, chunk.DepartmentID,
			chunk.ChunkIndex, chunk.Title, chunk.Content, sectionPath,
			nullInt(chunk.PageStart), nullInt(chunk.PageEnd), chunk.ContentHash,
			chunk.CharCount, metadata, chunk.CreatedAt,
		)
	}
	if _, err := t.tx.ExecContext(ctx, statement.String(), arguments...); err != nil {
		return mapWriteError("insert chunks", err)
	}
	return nil
}

func (t *mysqlTransaction) CreateRelation(ctx context.Context, relation DocumentRelation) error {
	_, err := t.tx.ExecContext(ctx, `
		INSERT INTO campus_document_relations (
			id, source_document_id, target_document_id, source_version_id,
			target_version_id, relation_type, description, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		relation.ID,
		relation.SourceDocumentID,
		relation.TargetDocumentID,
		nullString(relation.SourceVersionID),
		nullString(relation.TargetVersionID),
		relation.Type,
		relation.Description,
		relation.CreatedAt,
	)
	if err != nil {
		return mapWriteError("create document relation", err)
	}
	return nil
}

func (t *mysqlTransaction) CreateOutboxEvent(ctx context.Context, event OutboxEvent) error {
	_, err := t.tx.ExecContext(ctx, `
		INSERT INTO campus_outbox_events (
			id, aggregate_type, aggregate_id, event_type, payload, status,
			attempts, created_at, available_at, processed_at, last_error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		event.ID,
		event.AggregateType,
		event.AggregateID,
		event.EventType,
		[]byte(event.Payload),
		event.Status,
		event.Attempts,
		event.CreatedAt,
		event.AvailableAt,
		nullTime(event.ProcessedAt),
		event.LastError,
	)
	if err != nil {
		return mapWriteError("create outbox event", err)
	}
	return nil
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type scanner interface {
	Scan(...any) error
}

func getDepartment(ctx context.Context, query queryer, id DepartmentID, forUpdate bool) (Department, error) {
	statement := `SELECT id, name, category, created_at, updated_at FROM campus_departments WHERE id = ?`
	if forUpdate {
		statement += " FOR UPDATE"
	}
	return scanDepartment(query.QueryRowContext(ctx, statement, id))
}

func getDocument(ctx context.Context, query queryer, id string, forUpdate bool) (Document, error) {
	statement := documentSelect + " WHERE id = ?"
	if forUpdate {
		statement += " FOR UPDATE"
	}
	return scanDocument(query.QueryRowContext(ctx, statement, id))
}

func getVersion(ctx context.Context, query queryer, id string, forUpdate bool) (DocumentVersion, error) {
	statement := versionSelect + " WHERE id = ?"
	if forUpdate {
		statement += " FOR UPDATE"
	}
	return scanVersion(query.QueryRowContext(ctx, statement, id))
}

const documentSelect = `
	SELECT id, department_id, title, document_type, source_type, created_at, updated_at
	FROM campus_documents`

const versionSelect = `
	SELECT id, document_id, version, status, source_filename, source_sha256,
		effective_at, expires_at, supersedes_version_id,
		created_at, updated_at, activated_at, archived_at
	FROM campus_document_versions`

func scanDepartment(row scanner) (Department, error) {
	var department Department
	if err := row.Scan(&department.ID, &department.Name, &department.Category, &department.CreatedAt, &department.UpdatedAt); err != nil {
		return Department{}, mapReadError("scan department", err)
	}
	return department, nil
}

func scanDocument(row scanner) (Document, error) {
	var document Document
	if err := row.Scan(
		&document.ID,
		&document.DepartmentID,
		&document.Title,
		&document.DocumentType,
		&document.SourceType,
		&document.CreatedAt,
		&document.UpdatedAt,
	); err != nil {
		return Document{}, mapReadError("scan document", err)
	}
	return document, nil
}

func scanVersion(row scanner) (DocumentVersion, error) {
	var version DocumentVersion
	var status string
	var effectiveAt, expiresAt, activatedAt, archivedAt sql.NullTime
	var supersedes sql.NullString
	if err := row.Scan(
		&version.ID,
		&version.DocumentID,
		&version.Version,
		&status,
		&version.SourceFilename,
		&version.SourceSHA256,
		&effectiveAt,
		&expiresAt,
		&supersedes,
		&version.CreatedAt,
		&version.UpdatedAt,
		&activatedAt,
		&archivedAt,
	); err != nil {
		return DocumentVersion{}, mapReadError("scan document version", err)
	}
	version.Status = VersionStatus(status)
	version.EffectiveAt = timePointer(effectiveAt)
	version.ExpiresAt = timePointer(expiresAt)
	version.SupersedesVersionID = supersedes.String
	version.ActivatedAt = timePointer(activatedAt)
	version.ArchivedAt = timePointer(archivedAt)
	return version, nil
}

func scanValidatedChunk(row scanner) (ValidatedChunk, error) {
	var value ValidatedChunk
	var sectionPath, metadata []byte
	var pageStart, pageEnd sql.NullInt64
	var status string
	var effectiveAt, expiresAt, activatedAt, archivedAt sql.NullTime
	var supersedes sql.NullString
	if err := row.Scan(
		&value.Chunk.ID,
		&value.Chunk.DocumentID,
		&value.Chunk.VersionID,
		&value.Chunk.DepartmentID,
		&value.Chunk.ChunkIndex,
		&value.Chunk.Title,
		&value.Chunk.Content,
		&sectionPath,
		&pageStart,
		&pageEnd,
		&value.Chunk.ContentHash,
		&value.Chunk.CharCount,
		&metadata,
		&value.Chunk.CreatedAt,
		&value.Document.ID,
		&value.Document.DepartmentID,
		&value.Document.Title,
		&value.Document.DocumentType,
		&value.Document.SourceType,
		&value.Document.CreatedAt,
		&value.Document.UpdatedAt,
		&value.Version.ID,
		&value.Version.DocumentID,
		&value.Version.Version,
		&status,
		&value.Version.SourceFilename,
		&value.Version.SourceSHA256,
		&effectiveAt,
		&expiresAt,
		&supersedes,
		&value.Version.CreatedAt,
		&value.Version.UpdatedAt,
		&activatedAt,
		&archivedAt,
	); err != nil {
		return ValidatedChunk{}, mapReadError("scan validated chunk", err)
	}
	if err := json.Unmarshal(sectionPath, &value.Chunk.SectionPath); err != nil {
		return ValidatedChunk{}, unavailable("decode chunk section path", err)
	}
	if err := json.Unmarshal(metadata, &value.Chunk.Metadata); err != nil {
		return ValidatedChunk{}, unavailable("decode chunk metadata", err)
	}
	value.Chunk.PageStart = intPointer(pageStart)
	value.Chunk.PageEnd = intPointer(pageEnd)
	value.Version.Status = VersionStatus(status)
	value.Version.EffectiveAt = timePointer(effectiveAt)
	value.Version.ExpiresAt = timePointer(expiresAt)
	value.Version.SupersedesVersionID = supersedes.String
	value.Version.ActivatedAt = timePointer(activatedAt)
	value.Version.ArchivedAt = timePointer(archivedAt)
	return value, nil
}

func buildValidateChunksQuery(chunkIDs []string, scope ValidationScope) (string, []any) {
	chunkPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(chunkIDs)), ",")
	departmentPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(scope.AllowedDepartments)), ",")
	statement := `
		SELECT
			c.id, c.document_id, c.version_id, c.department_id, c.chunk_index,
			c.title, c.content, c.section_path, c.page_start, c.page_end,
			c.content_hash, c.char_count, c.metadata, c.created_at,
			d.id, d.department_id, d.title, d.document_type, d.source_type,
			d.created_at, d.updated_at,
			v.id, v.document_id, v.version, v.status, v.source_filename,
			v.source_sha256, v.effective_at, v.expires_at,
			v.supersedes_version_id, v.created_at, v.updated_at,
			v.activated_at, v.archived_at
		FROM campus_chunks c
		JOIN campus_document_versions v
			ON v.id = c.version_id AND v.document_id = c.document_id
		JOIN campus_documents d
			ON d.id = c.document_id AND d.department_id = c.department_id
		JOIN campus_departments dep ON dep.id = c.department_id
		WHERE c.id IN (` + chunkPlaceholders + `)
			AND c.department_id IN (` + departmentPlaceholders + `)
			AND v.status = ?
			AND (v.effective_at IS NULL OR v.effective_at <= ?)
			AND (v.expires_at IS NULL OR v.expires_at > ?)`
	arguments := make([]any, 0, len(chunkIDs)+len(scope.AllowedDepartments)+3)
	for _, chunkID := range chunkIDs {
		arguments = append(arguments, chunkID)
	}
	for _, departmentID := range scope.AllowedDepartments {
		arguments = append(arguments, departmentID)
	}
	arguments = append(arguments, VersionActive, scope.AsOf, scope.AsOf)
	return statement, arguments
}

func buildHistoricalValidateChunksQuery(chunkIDs []string, scope ValidationScope) (string, []any) {
	chunkPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(chunkIDs)), ",")
	departmentPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(scope.AllowedDepartments)), ",")
	statement := `
		SELECT
			c.id, c.document_id, c.version_id, c.department_id, c.chunk_index,
			c.title, c.content, c.section_path, c.page_start, c.page_end,
			c.content_hash, c.char_count, c.metadata, c.created_at,
			d.id, d.department_id, d.title, d.document_type, d.source_type,
			d.created_at, d.updated_at,
			v.id, v.document_id, v.version, v.status, v.source_filename,
			v.source_sha256, v.effective_at, v.expires_at,
			v.supersedes_version_id, v.created_at, v.updated_at,
			v.activated_at, v.archived_at
		FROM campus_chunks c
		JOIN campus_document_versions v
			ON v.id = c.version_id AND v.document_id = c.document_id
		JOIN campus_documents d
			ON d.id = c.document_id AND d.department_id = c.department_id
		JOIN campus_departments dep ON dep.id = c.department_id
		WHERE c.id IN (` + chunkPlaceholders + `)
			AND c.department_id IN (` + departmentPlaceholders + `)
			AND v.status IN (?, ?)
			AND v.activated_at IS NOT NULL
			AND v.activated_at <= ?
			AND (v.archived_at IS NULL OR v.archived_at > ?)
			AND (v.effective_at IS NULL OR v.effective_at <= ?)
			AND (v.expires_at IS NULL OR v.expires_at > ?)`
	arguments := make([]any, 0, len(chunkIDs)+len(scope.AllowedDepartments)+6)
	for _, chunkID := range chunkIDs {
		arguments = append(arguments, chunkID)
	}
	for _, departmentID := range scope.AllowedDepartments {
		arguments = append(arguments, departmentID)
	}
	arguments = append(arguments, VersionActive, VersionArchived, scope.AsOf, scope.AsOf, scope.AsOf, scope.AsOf)
	return statement, arguments
}

func mapReadError(operation string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return unavailable(operation, err)
}

func mapWriteError(operation string, err error) error {
	var mysqlError *mysqldriver.MySQLError
	if errors.As(err, &mysqlError) {
		switch mysqlError.Number {
		case 1062, 1451, 1452, 3819:
			return fmt.Errorf("%w: %s: %v", ErrConflict, operation, err)
		}
	}
	return unavailable(operation, err)
}

func unavailable(operation string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, operation, err)
}

func nullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func nullTime(value *time.Time) sql.NullTime {
	if value == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *value, Valid: true}
}

func nullInt(value *int) sql.NullInt64 {
	if value == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*value), Valid: true}
}

func timePointer(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	return &value.Time
}

func intPointer(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	converted := int(value.Int64)
	return &converted
}

var _ Store = (*MySQLStore)(nil)
var _ Transaction = (*mysqlTransaction)(nil)
