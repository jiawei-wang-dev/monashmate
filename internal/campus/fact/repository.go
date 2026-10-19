package fact

import (
	"context"
	"time"
)

type Store interface {
	ListDepartments(context.Context) ([]Department, error)
	GetDepartment(context.Context, DepartmentID) (Department, error)
	CreateDepartment(context.Context, Department) error
	GetDocument(context.Context, string) (Document, error)
	GetVersion(context.Context, string) (DocumentVersion, error)
	ValidateChunks(context.Context, []string, ValidationScope) (map[string]ValidatedChunk, error)
	WithTransaction(context.Context, func(Transaction) error) error
}

type Transaction interface {
	CreateDocument(context.Context, Document) error
	GetDocument(context.Context, string) (Document, error)
	LockDocument(context.Context, string) (Document, error)
	CreateVersion(context.Context, DocumentVersion) error
	GetVersionForUpdate(context.Context, string) (DocumentVersion, error)
	FindVersionBySourceHash(context.Context, string, string) (DocumentVersion, error)
	FindActiveVersionForUpdate(context.Context, string) (DocumentVersion, error)
	UpdateVersionStatus(context.Context, string, VersionStatus, VersionStatus, VersionTimeUpdate) error
	InsertChunks(context.Context, []Chunk) error
	CreateRelation(context.Context, DocumentRelation) error
	CreateOutboxEvent(context.Context, OutboxEvent) error
}

type VersionTimeUpdate struct {
	UpdatedAt   time.Time
	ActivatedAt *time.Time
	ArchivedAt  *time.Time
}
