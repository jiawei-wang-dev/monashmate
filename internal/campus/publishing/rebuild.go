package publishing

import (
	"context"
	"fmt"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
)

// Rebuilder reconstructs one searchable active or pending version from the
// authoritative MySQL snapshot. It never changes version status.
type Rebuilder struct {
	loader   FactLoader
	index    IndexStore
	embedder embedding.Provider
	options  EmbeddingOptions
	bulkSize int
}

func NewRebuilder(loader FactLoader, index IndexStore, embedder embedding.Provider, options EmbeddingOptions, bulkSize int) (*Rebuilder, error) {
	if loader == nil || index == nil || embedder == nil || bulkSize <= 0 {
		return nil, fmt.Errorf("%w: loader, index, embedder, and positive bulk size are required", ErrInvalidArgument)
	}
	if err := options.Validate(); err != nil {
		return nil, err
	}
	if embedder.Dimension() != options.Dimension {
		return nil, fmt.Errorf("%w: embedding provider dimension does not match rebuild index", ErrInvalidArgument)
	}
	return &Rebuilder{loader: loader, index: index, embedder: embedder, options: options, bulkSize: bulkSize}, nil
}

func (r *Rebuilder) RebuildVersion(ctx context.Context, versionID string) error {
	snapshot, err := r.loader.LoadVersion(ctx, versionID)
	if err != nil {
		return err
	}
	if snapshot.Version.Status != fact.VersionActive && snapshot.Version.Status != fact.VersionPending {
		return fmt.Errorf("%w: only active or pending versions can be rebuilt", ErrStaleJob)
	}
	chunks := indexChunks(snapshot)
	processor := &Processor{embedder: r.embedder, embedding: r.options}
	if err := processor.embedChunks(ctx, chunks); err != nil {
		return err
	}
	if err := r.index.BulkUpsert(ctx, chunks, r.bulkSize); err != nil {
		return err
	}
	ids := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		ids = append(ids, chunk.ChunkID)
	}
	count, err := r.index.CountByVersion(ctx, versionID)
	if err != nil {
		return err
	}
	if count != int64(len(chunks)) {
		return fmt.Errorf("%w: rebuilt version count mismatch", ErrIndexValidation)
	}
	return r.index.CheckChunkIDs(ctx, versionID, ids)
}

func indexChunks(snapshot VersionSnapshot) []IndexChunk {
	chunks := make([]IndexChunk, 0, len(snapshot.Chunks))
	for _, chunk := range snapshot.Chunks {
		chunks = append(chunks, IndexChunk{ChunkID: chunk.ID, DocumentID: chunk.DocumentID,
			VersionID: chunk.VersionID, Department: chunk.DepartmentID, Title: chunk.Title,
			Content: chunk.Content, SectionPath: append([]string(nil), chunk.SectionPath...),
			ChunkIndex: chunk.ChunkIndex, PageStart: chunk.PageStart, PageEnd: chunk.PageEnd,
			ContentHash: chunk.ContentHash, Status: snapshot.Version.Status,
			EffectiveAt: snapshot.Version.EffectiveAt, ExpiresAt: snapshot.Version.ExpiresAt,
			Metadata: cloneMetadata(chunk.Metadata)})
	}
	return chunks
}
