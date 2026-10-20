package fact

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type Service struct {
	store Store
	now   func() time.Time
}

func NewService(store Store) (*Service, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: campus fact store is required", ErrInvalidArgument)
	}
	return &Service{store: store, now: time.Now}, nil
}

type PendingVersionInput struct {
	Document *Document
	Version  DocumentVersion
	Chunks   []Chunk
	Outbox   OutboxEvent
}

func (s *Service) ListDepartments(ctx context.Context) ([]Department, error) {
	return s.store.ListDepartments(ctx)
}

func (s *Service) GetDepartment(ctx context.Context, id DepartmentID) (Department, error) {
	if err := validateID("department ID", string(id)); err != nil {
		return Department{}, err
	}
	return s.store.GetDepartment(ctx, id)
}

func (s *Service) CreateDepartment(ctx context.Context, department Department) error {
	if err := department.Validate(); err != nil {
		return err
	}
	return s.store.CreateDepartment(ctx, department)
}

func (s *Service) CreateDocument(ctx context.Context, document Document) error {
	if err := document.Validate(); err != nil {
		return err
	}
	return s.store.WithTransaction(ctx, func(transaction Transaction) error {
		return transaction.CreateDocument(ctx, document)
	})
}

func (s *Service) GetDocument(ctx context.Context, id string) (Document, error) {
	if err := validateID("document ID", id); err != nil {
		return Document{}, err
	}
	return s.store.GetDocument(ctx, id)
}

func (s *Service) GetVersion(ctx context.Context, id string) (DocumentVersion, error) {
	if err := validateID("version ID", id); err != nil {
		return DocumentVersion{}, err
	}
	return s.store.GetVersion(ctx, id)
}

// CheckDuplicateSource performs an early duplicate check for ingestion. The
// same unique constraint and transaction check remain in CommitPendingVersion
// to close the race between this advisory check and the final commit.
func (s *Service) CheckDuplicateSource(ctx context.Context, documentID, sourceSHA256 string) error {
	if err := validateID("document ID", documentID); err != nil {
		return err
	}
	if !validSHA256(sourceSHA256) {
		return fmt.Errorf("%w: source SHA-256 must be 64 hexadecimal characters", ErrInvalidArgument)
	}
	return s.store.WithTransaction(ctx, func(transaction Transaction) error {
		_, err := transaction.FindVersionBySourceHash(ctx, documentID, sourceSHA256)
		switch {
		case err == nil:
			return ErrDuplicateSourceHash
		case errors.Is(err, ErrNotFound):
			return nil
		default:
			return err
		}
	})
}

// CommitPendingVersion writes a new logical document when supplied, its
// pending version, authoritative chunk bodies, and the outbox event in one
// transaction. A failure at any step rolls the complete unit back.
func (s *Service) CommitPendingVersion(ctx context.Context, input PendingVersionInput) error {
	if input.Version.Status != VersionPending {
		return fmt.Errorf("%w: new version status must be pending", ErrInvalidArgument)
	}
	if err := input.Version.Validate(); err != nil {
		return err
	}
	if len(input.Chunks) == 0 {
		return fmt.Errorf("%w: at least one chunk is required", ErrInvalidArgument)
	}
	if input.Outbox.Status != OutboxPending {
		return fmt.Errorf("%w: new outbox event status must be pending", ErrInvalidArgument)
	}
	if err := input.Outbox.Validate(); err != nil {
		return err
	}
	if input.Outbox.AggregateID != input.Version.ID {
		return fmt.Errorf("%w: outbox aggregate must be the pending version", ErrInvalidArgument)
	}
	if input.Outbox.AggregateType != OutboxAggregateDocumentVersion ||
		input.Outbox.EventType != OutboxEventDocumentVersionIndexRequested {
		return fmt.Errorf("%w: pending version requires the campus index request event", ErrInvalidArgument)
	}
	indexRequest, err := DecodeDocumentVersionIndexRequested(input.Outbox.Payload)
	if err != nil {
		return err
	}
	if indexRequest.VersionID != input.Version.ID || indexRequest.DocumentID != input.Version.DocumentID {
		return fmt.Errorf("%w: index request does not match the pending version", ErrInvalidArgument)
	}

	return s.store.WithTransaction(ctx, func(transaction Transaction) error {
		var document Document
		if input.Document != nil {
			document = *input.Document
			if err := document.Validate(); err != nil {
				return err
			}
			if err := transaction.CreateDocument(ctx, document); err != nil {
				return err
			}
		} else {
			var err error
			document, err = transaction.GetDocument(ctx, input.Version.DocumentID)
			if err != nil {
				return err
			}
		}
		if document.ID != input.Version.DocumentID {
			return fmt.Errorf("%w: version document does not match logical document", ErrInvalidArgument)
		}
		if indexRequest.DepartmentID != document.DepartmentID {
			return fmt.Errorf("%w: index request department does not match logical document", ErrInvalidArgument)
		}

		if _, err := transaction.FindVersionBySourceHash(
			ctx,
			document.ID,
			input.Version.SourceSHA256,
		); err == nil {
			return ErrDuplicateSourceHash
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}

		if input.Version.SupersedesVersionID != "" {
			previous, err := transaction.GetVersionForUpdate(ctx, input.Version.SupersedesVersionID)
			if err != nil {
				return err
			}
			if previous.DocumentID != document.ID {
				return fmt.Errorf("%w: superseded version belongs to another document", ErrInvalidArgument)
			}
		}
		if err := validateChunkSet(document, input.Version, input.Chunks); err != nil {
			return err
		}
		if err := transaction.CreateVersion(ctx, input.Version); err != nil {
			return err
		}
		if err := transaction.InsertChunks(ctx, input.Chunks); err != nil {
			return err
		}
		return transaction.CreateOutboxEvent(ctx, input.Outbox)
	})
}

func (s *Service) ActivateVersion(ctx context.Context, documentID, versionID string) error {
	if err := validateID("document ID", documentID); err != nil {
		return err
	}
	if err := validateID("version ID", versionID); err != nil {
		return err
	}
	return s.store.WithTransaction(ctx, func(transaction Transaction) error {
		document, err := transaction.LockDocument(ctx, documentID)
		if err != nil {
			return err
		}
		target, err := transaction.GetVersionForUpdate(ctx, versionID)
		if err != nil {
			return err
		}
		if target.DocumentID != document.ID {
			return fmt.Errorf("%w: target version belongs to another document", ErrInvalidArgument)
		}
		if target.Status != VersionPending || !CanTransitionVersion(target.Status, VersionActive) {
			return fmt.Errorf("%w: version %s cannot transition from %s to active", ErrConflict, versionID, target.Status)
		}
		now := s.now().UTC()
		if target.EffectiveAt != nil && target.EffectiveAt.After(now) {
			return fmt.Errorf(
				"%w: version %s becomes effective at %s after activation time %s",
				ErrVersionNotEffective,
				versionID,
				target.EffectiveAt.UTC().Format(time.RFC3339Nano),
				now.Format(time.RFC3339Nano),
			)
		}
		if target.ExpiresAt != nil && !target.ExpiresAt.After(now) {
			return fmt.Errorf(
				"%w: version %s expired at %s on or before activation time %s",
				ErrVersionExpired,
				versionID,
				target.ExpiresAt.UTC().Format(time.RFC3339Nano),
				now.Format(time.RFC3339Nano),
			)
		}

		active, err := transaction.FindActiveVersionForUpdate(ctx, documentID)
		switch {
		case err == nil:
			if active.ID == target.ID {
				return fmt.Errorf("%w: target version is already active", ErrConflict)
			}
			if target.SupersedesVersionID != active.ID {
				return fmt.Errorf("%w: target version does not supersede the current active version", ErrConflict)
			}
			if err := transaction.UpdateVersionStatus(ctx, active.ID, VersionActive, VersionArchived, VersionTimeUpdate{
				UpdatedAt:  now,
				ArchivedAt: &now,
			}); err != nil {
				return err
			}
		case errors.Is(err, ErrNotFound):
			if target.SupersedesVersionID != "" {
				return fmt.Errorf("%w: no active version matches the supersedes link", ErrConflict)
			}
		default:
			return err
		}

		return transaction.UpdateVersionStatus(ctx, target.ID, VersionPending, VersionActive, VersionTimeUpdate{
			UpdatedAt:   now,
			ActivatedAt: &now,
		})
	})
}

func (s *Service) FailPendingVersion(ctx context.Context, documentID, versionID string) error {
	if err := validateID("document ID", documentID); err != nil {
		return err
	}
	if err := validateID("version ID", versionID); err != nil {
		return err
	}
	return s.store.WithTransaction(ctx, func(transaction Transaction) error {
		document, err := transaction.LockDocument(ctx, documentID)
		if err != nil {
			return err
		}
		version, err := transaction.GetVersionForUpdate(ctx, versionID)
		if err != nil {
			return err
		}
		if version.DocumentID != document.ID || !CanTransitionVersion(version.Status, VersionFailed) {
			return fmt.Errorf("%w: version cannot transition to failed", ErrConflict)
		}
		now := s.now().UTC()
		return transaction.UpdateVersionStatus(ctx, version.ID, VersionPending, VersionFailed, VersionTimeUpdate{UpdatedAt: now})
	})
}

func (s *Service) ValidateChunks(
	ctx context.Context,
	chunkIDs []string,
	scope ValidationScope,
) (map[string]ValidatedChunk, error) {
	if len(chunkIDs) == 0 {
		return map[string]ValidatedChunk{}, nil
	}
	for _, chunkID := range chunkIDs {
		if err := validateID("chunk ID", chunkID); err != nil {
			return nil, err
		}
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	return s.store.ValidateChunks(ctx, uniqueStrings(chunkIDs), scope)
}

func validateChunkSet(document Document, version DocumentVersion, chunks []Chunk) error {
	seenIDs := make(map[string]struct{}, len(chunks))
	seenIndexes := make(map[int]struct{}, len(chunks))
	for _, chunk := range chunks {
		if err := chunk.Validate(); err != nil {
			return err
		}
		if chunk.DocumentID != document.ID || chunk.VersionID != version.ID || chunk.DepartmentID != document.DepartmentID {
			return fmt.Errorf("%w: chunk document, version, or department is inconsistent", ErrInvalidArgument)
		}
		if _, exists := seenIDs[chunk.ID]; exists {
			return fmt.Errorf("%w: duplicate chunk ID %q", ErrInvalidArgument, chunk.ID)
		}
		if _, exists := seenIndexes[chunk.ChunkIndex]; exists {
			return fmt.Errorf("%w: duplicate chunk index %d", ErrInvalidArgument, chunk.ChunkIndex)
		}
		seenIDs[chunk.ID] = struct{}{}
		seenIndexes[chunk.ChunkIndex] = struct{}{}
	}
	return nil
}

func uniqueStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
