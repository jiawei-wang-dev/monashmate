package publishing

import (
	"context"
	"errors"
	"fmt"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"go.opentelemetry.io/otel/attribute"
)

type Processor struct {
	loader    FactLoader
	index     IndexStore
	activator Activator
	bulkSize  int
}

func NewProcessor(loader FactLoader, index IndexStore, activator Activator, bulkSize int) (*Processor, error) {
	if loader == nil || index == nil || activator == nil {
		return nil, fmt.Errorf("%w: fact loader, index store, and activator are required", ErrInvalidArgument)
	}
	if bulkSize <= 0 {
		return nil, fmt.Errorf("%w: bulk size must be positive", ErrInvalidArgument)
	}
	return &Processor{loader: loader, index: index, activator: activator, bulkSize: bulkSize}, nil
}

func (p *Processor) Process(ctx context.Context, message StreamMessage) (resultErr error) {
	if err := message.Validate(); err != nil {
		return err
	}
	ctx, span := observability.StartSpan(ctx, "campus.index.process_version",
		attribute.String("event_id", message.EventID),
		attribute.String("document_id", message.DocumentID),
		attribute.String("version_id", message.VersionID),
		attribute.String("department_id", string(message.DepartmentID)))
	defer func() {
		if resultErr != nil {
			observability.MarkError(span, "Campus index processing failed")
		}
		span.End()
	}()

	snapshot, err := p.loader.LoadVersion(ctx, message.VersionID)
	if err != nil {
		return err
	}
	if snapshot.Document.ID != message.DocumentID || snapshot.Document.DepartmentID != message.DepartmentID ||
		snapshot.Version.DocumentID != message.DocumentID {
		return fmt.Errorf("%w: stream identity does not match authoritative fact", ErrStaleJob)
	}
	switch snapshot.Version.Status {
	case fact.VersionArchived, fact.VersionFailed:
		return fmt.Errorf("%w: version %s is %s", ErrStaleJob, snapshot.Version.ID, snapshot.Version.Status)
	case fact.VersionPending, fact.VersionActive:
	default:
		return fmt.Errorf("%w: unsupported version status %s", ErrStaleJob, snapshot.Version.Status)
	}

	chunks := make([]IndexChunk, 0, len(snapshot.Chunks))
	chunkIDs := make([]string, 0, len(snapshot.Chunks))
	for _, chunk := range snapshot.Chunks {
		chunks = append(chunks, IndexChunk{
			ChunkID: chunk.ID, DocumentID: chunk.DocumentID, VersionID: chunk.VersionID,
			Department: chunk.DepartmentID, Title: chunk.Title, Content: chunk.Content,
			SectionPath: append([]string(nil), chunk.SectionPath...), ChunkIndex: chunk.ChunkIndex,
			PageStart: chunk.PageStart, PageEnd: chunk.PageEnd, ContentHash: chunk.ContentHash,
			Status: fact.VersionActive, EffectiveAt: snapshot.Version.EffectiveAt,
			ExpiresAt: snapshot.Version.ExpiresAt, Metadata: cloneMetadata(chunk.Metadata),
		})
		chunkIDs = append(chunkIDs, chunk.ID)
	}
	if err := p.index.BulkUpsert(ctx, chunks, p.bulkSize); err != nil {
		return err
	}
	count, err := p.index.CountByVersion(ctx, snapshot.Version.ID)
	if err != nil {
		return err
	}
	if count != int64(len(snapshot.Chunks)) {
		return fmt.Errorf("%w: version %s expected %d chunks but index contains %d",
			ErrIndexValidation, snapshot.Version.ID, len(snapshot.Chunks), count)
	}
	if err := p.index.CheckChunkIDs(ctx, snapshot.Version.ID, chunkIDs); err != nil {
		return err
	}

	if snapshot.Version.Status == fact.VersionActive {
		return nil
	}
	err = p.activator.ActivateVersion(ctx, snapshot.Document.ID, snapshot.Version.ID)
	metrics.ObserveCampusActivation(err == nil)
	if err == nil {
		return nil
	}
	current, readErr := p.activator.GetVersion(ctx, snapshot.Version.ID)
	if readErr == nil && current.Status == fact.VersionActive {
		return nil
	}
	if errors.Is(err, fact.ErrConflict) {
		return fmt.Errorf("%w: %v", ErrStaleJob, err)
	}
	return err
}

func (p *Processor) Fail(ctx context.Context, message StreamMessage) error {
	version, err := p.activator.GetVersion(ctx, message.VersionID)
	if err != nil {
		return err
	}
	if version.Status != fact.VersionPending {
		return nil
	}
	return p.activator.FailPendingVersion(ctx, message.DocumentID, message.VersionID)
}

func cloneMetadata(source map[string]any) map[string]any {
	if source == nil {
		return map[string]any{}
	}
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}
