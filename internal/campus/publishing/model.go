package publishing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

var (
	ErrInvalidArgument = errors.New("invalid campus publishing argument")
	ErrUnavailable     = errors.New("campus publishing dependency unavailable")
	ErrIndexValidation = errors.New("campus index validation failed")
	ErrStaleJob        = errors.New("stale campus index job")
)

type Config struct {
	StreamKey       string
	DeadLetterKey   string
	ConsumerGroup   string
	ConsumerName    string
	RelayBatchSize  int
	WorkerBatchSize int
	BulkSize        int
	MaxAttempts     int
	RelayPoll       time.Duration
	WorkerBlock     time.Duration
	ClaimIdle       time.Duration
	BaseBackoff     time.Duration
	MaxBackoff      time.Duration
	ShutdownTimeout time.Duration
}

func (c Config) Validate() error {
	for name, value := range map[string]string{
		"stream key": c.StreamKey, "dead-letter key": c.DeadLetterKey,
		"consumer group": c.ConsumerGroup, "consumer name": c.ConsumerName,
	} {
		if value == "" {
			return fmt.Errorf("%w: %s is required", ErrInvalidArgument, name)
		}
	}
	for name, value := range map[string]int{
		"relay batch size": c.RelayBatchSize, "worker batch size": c.WorkerBatchSize,
		"bulk size": c.BulkSize, "max attempts": c.MaxAttempts,
	} {
		if value <= 0 {
			return fmt.Errorf("%w: %s must be positive", ErrInvalidArgument, name)
		}
	}
	for name, value := range map[string]time.Duration{
		"relay poll": c.RelayPoll, "worker block": c.WorkerBlock,
		"claim idle": c.ClaimIdle, "base backoff": c.BaseBackoff, "max backoff": c.MaxBackoff,
		"shutdown timeout": c.ShutdownTimeout,
	} {
		if value <= 0 {
			return fmt.Errorf("%w: %s must be positive", ErrInvalidArgument, name)
		}
	}
	if c.MaxBackoff < c.BaseBackoff {
		return fmt.Errorf("%w: max backoff must not be shorter than base backoff", ErrInvalidArgument)
	}
	return nil
}

type StreamMessage struct {
	ID           string
	EventID      string
	EventType    string
	VersionID    string
	DocumentID   string
	DepartmentID fact.DepartmentID
	Attempt      int
	TraceID      string
}

func (m StreamMessage) Validate() error {
	if m.EventID == "" || m.EventType == "" || m.VersionID == "" || m.DocumentID == "" || m.DepartmentID == "" {
		return fmt.Errorf("%w: stream message identity fields are required", ErrInvalidArgument)
	}
	if m.EventType != fact.OutboxEventDocumentVersionIndexRequested {
		return fmt.Errorf("%w: unsupported event type %q", ErrInvalidArgument, m.EventType)
	}
	return nil
}

type VersionSnapshot struct {
	Document fact.Document
	Version  fact.DocumentVersion
	Chunks   []fact.Chunk
}

// RebuildTarget identifies one currently effective authoritative version and
// its expected MySQL corpus size. It contains no document content.
type RebuildTarget struct {
	VersionID  string
	DocumentID string
	ChunkCount int
}

type IndexChunk struct {
	ChunkID               string             `json:"chunk_id"`
	DocumentID            string             `json:"document_id"`
	VersionID             string             `json:"version_id"`
	Department            fact.DepartmentID  `json:"department_id"`
	Title                 string             `json:"title"`
	Content               string             `json:"content"`
	SectionPath           []string           `json:"section_path"`
	ChunkIndex            int                `json:"chunk_index"`
	PageStart             *int               `json:"page_start,omitempty"`
	PageEnd               *int               `json:"page_end,omitempty"`
	ContentHash           string             `json:"content_hash"`
	Status                fact.VersionStatus `json:"status"`
	EffectiveAt           *time.Time         `json:"effective_at,omitempty"`
	ExpiresAt             *time.Time         `json:"expires_at,omitempty"`
	Metadata              map[string]any     `json:"metadata"`
	Embedding             []float32          `json:"embedding,omitempty"`
	EmbeddingModel        string             `json:"embedding_model,omitempty"`
	EmbeddingDimension    int                `json:"embedding_dimension,omitempty"`
	EmbeddingInputVersion string             `json:"embedding_input_version,omitempty"`
}

const EmbeddingInputVersionV1 = "campus-title-section-content-v1"

type EmbeddingOptions struct {
	Model     string
	Dimension int
	BatchSize int
}

func (o EmbeddingOptions) Validate() error {
	if o.Model == "" || o.Dimension <= 0 || o.BatchSize <= 0 {
		return fmt.Errorf("%w: embedding model, dimension, and batch size are required", ErrInvalidArgument)
	}
	return nil
}

type OutboxStore interface {
	Claim(context.Context, time.Time, int, int, time.Duration) ([]fact.OutboxEvent, error)
	Retry(context.Context, string, time.Time, string) error
	MarkProcessed(context.Context, string, time.Time) error
	MarkFailed(context.Context, string, string) error
	CountByStatus(context.Context) (map[fact.OutboxStatus]int64, error)
}

type FactLoader interface {
	LoadVersion(context.Context, string) (VersionSnapshot, error)
}

type Stream interface {
	EnsureGroup(context.Context) error
	Publish(context.Context, StreamMessage) (string, error)
	Read(context.Context, int, time.Duration) ([]StreamMessage, error)
	Reclaim(context.Context, time.Duration, int) ([]StreamMessage, error)
	DeliveryCount(context.Context, string) (int64, error)
	Ack(context.Context, string) error
	DeadLetter(context.Context, StreamMessage, string) error
	PendingCount(context.Context) (int64, error)
}

type IndexStore interface {
	EnsureIndex(context.Context) error
	BulkUpsert(context.Context, []IndexChunk, int) error
	CountByVersion(context.Context, string) (int64, error)
	CheckChunkIDs(context.Context, string, []string) error
}

type Activator interface {
	GetVersion(context.Context, string) (fact.DocumentVersion, error)
	ActivateVersion(context.Context, string, string) error
	FailPendingVersion(context.Context, string, string) error
}

func retryBackoff(base, maximum time.Duration, attempt int) time.Duration {
	if attempt <= 1 {
		return base
	}
	result := base
	for current := 1; current < attempt && result < maximum; current++ {
		result *= 2
		if result > maximum {
			return maximum
		}
	}
	return result
}
