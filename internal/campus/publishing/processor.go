package publishing

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"go.opentelemetry.io/otel/attribute"
)

type Processor struct {
	loader    FactLoader
	index     IndexStore
	activator Activator
	bulkSize  int
	embedder  embedding.Provider
	embedding EmbeddingOptions
}

func NewProcessorWithEmbedding(
	loader FactLoader,
	index IndexStore,
	activator Activator,
	embedder embedding.Provider,
	embeddingOptions EmbeddingOptions,
	bulkSize int,
) (*Processor, error) {
	processor, err := NewProcessor(loader, index, activator, bulkSize)
	if err != nil {
		return nil, err
	}
	if embedder == nil {
		return nil, fmt.Errorf("%w: embedding provider is required", ErrInvalidArgument)
	}
	if err := embeddingOptions.Validate(); err != nil {
		return nil, err
	}
	if embedder.Dimension() != embeddingOptions.Dimension {
		return nil, fmt.Errorf("%w: embedding provider dimension %d does not match configured dimension %d",
			ErrInvalidArgument, embedder.Dimension(), embeddingOptions.Dimension)
	}
	processor.embedder = embedder
	processor.embedding = embeddingOptions
	return processor, nil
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

	chunks := indexChunks(snapshot)
	chunkIDs := make([]string, 0, len(snapshot.Chunks))
	for _, chunk := range snapshot.Chunks {
		chunkIDs = append(chunkIDs, chunk.ID)
	}
	for index := range chunks {
		chunks[index].Status = fact.VersionActive
	}
	if p.embedder != nil {
		if err := p.embedChunks(ctx, chunks); err != nil {
			return err
		}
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

func EmbeddingInput(chunk IndexChunk) string {
	parts := make([]string, 0, 3)
	if title := strings.TrimSpace(chunk.Title); title != "" {
		parts = append(parts, title)
	}
	if section := strings.TrimSpace(strings.Join(chunk.SectionPath, " > ")); section != "" {
		parts = append(parts, section)
	}
	if content := strings.TrimSpace(chunk.Content); content != "" {
		parts = append(parts, content)
	}
	return strings.Join(parts, "\n")
}

func (p *Processor) embedChunks(ctx context.Context, chunks []IndexChunk) error {
	for start := 0; start < len(chunks); start += p.embedding.BatchSize {
		end := min(start+p.embedding.BatchSize, len(chunks))
		inputs := make([]string, 0, end-start)
		for index := start; index < end; index++ {
			inputs = append(inputs, EmbeddingInput(chunks[index]))
		}
		vectors, err := p.embedder.Embed(ctx, inputs)
		if err != nil {
			return fmt.Errorf("%w: embed campus chunks: %v", ErrUnavailable, err)
		}
		if len(vectors) != len(inputs) {
			return fmt.Errorf("%w: embedding provider returned %d vectors for %d chunks",
				ErrIndexValidation, len(vectors), len(inputs))
		}
		for offset, vector := range vectors {
			if len(vector) != p.embedding.Dimension {
				return fmt.Errorf("%w: embedding vector dimension %d does not match %d",
					ErrIndexValidation, len(vector), p.embedding.Dimension)
			}
			chunk := &chunks[start+offset]
			chunk.Embedding = append([]float32(nil), vector...)
			chunk.EmbeddingModel = p.embedding.Model
			chunk.EmbeddingDimension = p.embedding.Dimension
			chunk.EmbeddingInputVersion = EmbeddingInputVersionV1
		}
	}
	return nil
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
