package publishing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestRelayPublishesPendingEventAndDoesNotReceiveProcessedEvents(t *testing.T) {
	event := publishingEvent(t, 0)
	outbox := &outboxFake{claimed: []fact.OutboxEvent{event}}
	stream := &streamFake{}
	relay := newTestRelay(t, outbox, stream)
	relay.now = func() time.Time { return event.CreatedAt }
	if err := relay.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if len(stream.published) != 1 || stream.published[0].VersionID != "ver_1" {
		t.Fatalf("published = %#v", stream.published)
	}
	if outbox.claimCalls != 1 || outbox.retried != "" || outbox.failed != "" {
		t.Fatalf("outbox = %#v", outbox)
	}

	outbox.claimed = nil
	if err := relay.RunOnce(context.Background()); err != nil {
		t.Fatalf("processed RunOnce() error = %v", err)
	}
	if len(stream.published) != 1 {
		t.Fatalf("processed event was republished: %#v", stream.published)
	}
}

func TestRelayRetriesPublishFailureAndFailsAtMaximumAttempts(t *testing.T) {
	for _, test := range []struct {
		name     string
		attempts int
		failed   bool
	}{
		{name: "retryable", attempts: 1},
		{name: "exhausted", attempts: 3, failed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			event := publishingEvent(t, test.attempts)
			outbox := &outboxFake{claimed: []fact.OutboxEvent{event}}
			stream := &streamFake{publishErr: errors.New("redis unavailable")}
			relay := newTestRelay(t, outbox, stream)
			relay.now = func() time.Time { return event.CreatedAt }
			if err := relay.RunOnce(context.Background()); err == nil {
				t.Fatal("RunOnce() error = nil")
			}
			if test.failed && outbox.failed != event.ID {
				t.Fatalf("failed event = %q", outbox.failed)
			}
			if !test.failed && outbox.retried != event.ID {
				t.Fatalf("retried event = %q", outbox.retried)
			}
		})
	}
}

func TestWorkerACKsOnlyAfterProcessingAndMarksOutboxProcessed(t *testing.T) {
	message := publishingMessage()
	stream := &streamFake{read: []StreamMessage{message}, deliveryCount: 1}
	outbox := &outboxFake{}
	processor := &processorFake{}
	worker := newTestWorker(t, stream, outbox, processor)
	worker.now = func() time.Time { return time.Date(2026, 10, 20, 3, 0, 0, 0, time.UTC) }
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if stream.acked != message.ID || outbox.processed != message.EventID || processor.processed != 1 {
		t.Fatalf("stream=%#v outbox=%#v processor=%#v", stream, outbox, processor)
	}
}

func TestWorkerLeavesRetryableFailurePendingAndDeadLettersExhaustedFailure(t *testing.T) {
	for _, test := range []struct {
		name       string
		deliveries int64
		wantACK    bool
		wantFail   bool
	}{
		{name: "retry", deliveries: 1},
		{name: "exhausted", deliveries: 3, wantACK: true, wantFail: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			message := publishingMessage()
			stream := &streamFake{read: []StreamMessage{message}, deliveryCount: test.deliveries}
			outbox := &outboxFake{}
			processor := &processorFake{processErr: errors.New("Elasticsearch unavailable")}
			worker := newTestWorker(t, stream, outbox, processor)
			if err := worker.RunOnce(context.Background()); err != nil {
				t.Fatalf("RunOnce() error = %v", err)
			}
			if (stream.acked != "") != test.wantACK || (processor.failed != 0) != test.wantFail {
				t.Fatalf("acked=%q processor.failed=%d", stream.acked, processor.failed)
			}
			if test.wantFail && (stream.deadLettered != message.ID || outbox.failed != message.EventID) {
				t.Fatalf("stream=%#v outbox=%#v", stream, outbox)
			}
		})
	}
}

func TestWorkerTerminatesStaleJobWithoutFailingVersion(t *testing.T) {
	message := publishingMessage()
	stream := &streamFake{read: []StreamMessage{message}, deliveryCount: 1}
	outbox := &outboxFake{}
	processor := &processorFake{processErr: ErrStaleJob}
	worker := newTestWorker(t, stream, outbox, processor)
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if processor.failed != 0 || stream.acked != message.ID || stream.deadLettered != message.ID {
		t.Fatalf("processor=%#v stream=%#v", processor, stream)
	}
}

func TestWorkerLetsCurrentMessageFinishAfterShutdownSignal(t *testing.T) {
	message := publishingMessage()
	stream := &streamFake{read: []StreamMessage{message}, deliveryCount: 1}
	outbox := &outboxFake{}
	processor := &processorFake{}
	worker := newTestWorker(t, stream, outbox, processor)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if processor.sawCanceled || stream.acked != message.ID {
		t.Fatalf("processor saw canceled=%t, acked=%q", processor.sawCanceled, stream.acked)
	}
}

func TestProcessorIndexesValidatesThenActivatesAndTreatsAlreadyActiveAsSuccess(t *testing.T) {
	for _, status := range []fact.VersionStatus{fact.VersionPending, fact.VersionActive} {
		t.Run(string(status), func(t *testing.T) {
			loader := &loaderFake{snapshot: publishingSnapshot(status)}
			index := &indexFake{count: 1}
			activator := &activatorFake{version: loader.snapshot.Version}
			processor, _ := NewProcessor(loader, index, activator, 10)
			if err := processor.Process(context.Background(), publishingMessage()); err != nil {
				t.Fatalf("Process() error = %v", err)
			}
			wantActivation := 0
			if status == fact.VersionPending {
				wantActivation = 1
			}
			if index.bulkCalls != 1 || index.checkCalls != 1 || activator.activateCalls != wantActivation {
				t.Fatalf("index=%#v activator=%#v", index, activator)
			}
		})
	}
}

func TestProcessorDoesNotActivateWhenIndexingOrValidationFails(t *testing.T) {
	for _, test := range []struct {
		name     string
		indexErr error
		count    int64
	}{
		{name: "bulk unavailable", indexErr: errors.New("bulk failure"), count: 1},
		{name: "count mismatch", count: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			loader := &loaderFake{snapshot: publishingSnapshot(fact.VersionPending)}
			index := &indexFake{bulkErr: test.indexErr, count: test.count}
			activator := &activatorFake{version: loader.snapshot.Version}
			processor, _ := NewProcessor(loader, index, activator, 10)
			if err := processor.Process(context.Background(), publishingMessage()); err == nil {
				t.Fatal("Process() error = nil")
			}
			if activator.activateCalls != 0 {
				t.Fatalf("activation calls = %d", activator.activateCalls)
			}
		})
	}
}

func TestProcessorEmbedsStableInputBeforeIndexAndHasNoFailureFallback(t *testing.T) {
	loader := &loaderFake{snapshot: publishingSnapshot(fact.VersionPending)}
	loader.snapshot.Chunks[0].SectionPath = []string{"Enrollment", "Deadlines"}
	index := &indexFake{count: 1}
	activator := &activatorFake{version: loader.snapshot.Version}
	embedder := &embeddingFake{dimension: 3, vectors: [][]float32{{1, 0, 0}}}
	processor, err := NewProcessorWithEmbedding(loader, index, activator, embedder,
		EmbeddingOptions{Model: "embed-v1", Dimension: 3, BatchSize: 8}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := processor.Process(context.Background(), publishingMessage()); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if len(embedder.inputs) != 1 || embedder.inputs[0] != "Policy\nEnrollment > Deadlines\ncontent" {
		t.Fatalf("embedding inputs = %#v", embedder.inputs)
	}
	if len(index.chunks) != 1 || len(index.chunks[0].Embedding) != 3 ||
		index.chunks[0].EmbeddingModel != "embed-v1" || index.chunks[0].EmbeddingInputVersion != EmbeddingInputVersionV1 {
		t.Fatalf("indexed chunks = %#v", index.chunks)
	}
	if activator.activateCalls != 1 {
		t.Fatalf("activation calls = %d", activator.activateCalls)
	}
}

func TestProcessorEmbeddingFailureOrDimensionMismatchNeverIndexesOrActivates(t *testing.T) {
	for _, test := range []struct {
		name     string
		embedder *embeddingFake
	}{
		{name: "provider failure", embedder: &embeddingFake{dimension: 3, err: errors.New("provider unavailable")}},
		{name: "dimension mismatch", embedder: &embeddingFake{dimension: 3, vectors: [][]float32{{1, 0}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			loader := &loaderFake{snapshot: publishingSnapshot(fact.VersionPending)}
			index := &indexFake{count: 1}
			activator := &activatorFake{version: loader.snapshot.Version}
			processor, err := NewProcessorWithEmbedding(loader, index, activator, test.embedder,
				EmbeddingOptions{Model: "embed-v1", Dimension: 3, BatchSize: 8}, 10)
			if err != nil {
				t.Fatal(err)
			}
			if err := processor.Process(context.Background(), publishingMessage()); err == nil {
				t.Fatal("Process() error = nil")
			}
			if index.bulkCalls != 0 || activator.activateCalls != 0 {
				t.Fatalf("bulk calls=%d activation calls=%d", index.bulkCalls, activator.activateCalls)
			}
		})
	}
}

func TestRebuilderAcceptsActiveAndPendingWithoutActivation(t *testing.T) {
	for _, status := range []fact.VersionStatus{fact.VersionActive, fact.VersionPending} {
		loader := &loaderFake{snapshot: publishingSnapshot(status)}
		index := &indexFake{count: 1}
		rebuilder, err := NewRebuilder(loader, index, &embeddingFake{dimension: 2, vectors: [][]float32{{1, 0}}},
			EmbeddingOptions{Model: "embed-v1", Dimension: 2, BatchSize: 4}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if err := rebuilder.RebuildVersion(context.Background(), "ver_1"); err != nil {
			t.Fatalf("RebuildVersion(%s) error = %v", status, err)
		}
		if err := rebuilder.RebuildVersion(context.Background(), "ver_1"); err != nil {
			t.Fatalf("idempotent RebuildVersion(%s) error = %v", status, err)
		}
		if index.bulkCalls != 2 || index.checkCalls != 2 {
			t.Fatalf("index = %#v", index)
		}
	}
}

func TestProcessorClassifiesActivationConflictButRetriesTimeErrors(t *testing.T) {
	for _, test := range []struct {
		name      string
		activate  error
		wantStale bool
	}{
		{name: "stale", activate: fact.ErrConflict, wantStale: true},
		{name: "future", activate: fact.ErrVersionNotEffective},
		{name: "expired", activate: fact.ErrVersionExpired},
	} {
		t.Run(test.name, func(t *testing.T) {
			loader := &loaderFake{snapshot: publishingSnapshot(fact.VersionPending)}
			index := &indexFake{count: 1}
			activator := &activatorFake{version: loader.snapshot.Version, activateErr: test.activate}
			processor, _ := NewProcessor(loader, index, activator, 10)
			err := processor.Process(context.Background(), publishingMessage())
			if err == nil || errors.Is(err, ErrStaleJob) != test.wantStale {
				t.Fatalf("Process() error = %v, wantStale=%t", err, test.wantStale)
			}
		})
	}
}

func publishingEvent(t *testing.T, attempts int) fact.OutboxEvent {
	t.Helper()
	now := time.Date(2026, 10, 20, 1, 0, 0, 0, time.UTC)
	payload, err := json.Marshal(fact.DocumentVersionIndexRequestedPayload{
		SchemaVersion: fact.OutboxIndexRequestedPayloadSchemaVersionV1,
		VersionID:     "ver_1", DocumentID: "doc_1", DepartmentID: fact.DepartmentJWC, RequestedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return fact.OutboxEvent{
		ID: "event_1", AggregateType: fact.OutboxAggregateDocumentVersion, AggregateID: "ver_1",
		EventType: fact.OutboxEventDocumentVersionIndexRequested, Payload: payload,
		Status: fact.OutboxProcessing, Attempts: attempts, CreatedAt: now, AvailableAt: now,
	}
}

func publishingMessage() StreamMessage {
	return StreamMessage{ID: "1-0", EventID: "event_1", EventType: fact.OutboxEventDocumentVersionIndexRequested,
		VersionID: "ver_1", DocumentID: "doc_1", DepartmentID: fact.DepartmentJWC, Attempt: 1}
}

func publishingSnapshot(status fact.VersionStatus) VersionSnapshot {
	now := time.Date(2026, 10, 20, 1, 0, 0, 0, time.UTC)
	return VersionSnapshot{
		Document: fact.Document{ID: "doc_1", DepartmentID: fact.DepartmentJWC},
		Version:  fact.DocumentVersion{ID: "ver_1", DocumentID: "doc_1", Status: status},
		Chunks: []fact.Chunk{{ID: "chunk_1", DocumentID: "doc_1", VersionID: "ver_1", DepartmentID: fact.DepartmentJWC,
			Title: "Policy", Content: "content", ContentHash: strings.Repeat("a", 64), Metadata: map[string]any{"test": true}, CreatedAt: now}},
	}
}

func testConfig() Config {
	return Config{StreamKey: "campus:test:stream", DeadLetterKey: "campus:test:dlq", ConsumerGroup: "campus-test",
		ConsumerName: "worker-test", RelayBatchSize: 10, WorkerBatchSize: 10, BulkSize: 10, MaxAttempts: 3,
		RelayPoll: time.Millisecond, WorkerBlock: time.Millisecond, ClaimIdle: time.Second,
		BaseBackoff: time.Millisecond, MaxBackoff: time.Second, ShutdownTimeout: time.Second}
}

func newTestRelay(t *testing.T, outbox OutboxStore, stream Stream) *Relay {
	t.Helper()
	value, err := NewRelay(outbox, stream, testConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func newTestWorker(t *testing.T, stream Stream, outbox OutboxStore, processor VersionProcessor) *Worker {
	t.Helper()
	value, err := NewWorker(stream, outbox, processor, testConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

type outboxFake struct {
	claimed     []fact.OutboxEvent
	claimCalls  int
	retried     string
	processed   string
	failed      string
	retryAt     time.Time
	failedError string
}

func (f *outboxFake) Claim(context.Context, time.Time, int, int, time.Duration) ([]fact.OutboxEvent, error) {
	f.claimCalls++
	return append([]fact.OutboxEvent(nil), f.claimed...), nil
}
func (f *outboxFake) Retry(_ context.Context, id string, at time.Time, _ string) error {
	f.retried, f.retryAt = id, at
	return nil
}
func (f *outboxFake) MarkProcessed(_ context.Context, id string, _ time.Time) error {
	f.processed = id
	return nil
}
func (f *outboxFake) MarkFailed(_ context.Context, id, message string) error {
	f.failed, f.failedError = id, message
	return nil
}
func (f *outboxFake) CountByStatus(context.Context) (map[fact.OutboxStatus]int64, error) {
	return map[fact.OutboxStatus]int64{}, nil
}

type streamFake struct {
	published     []StreamMessage
	publishErr    error
	read          []StreamMessage
	reclaimed     []StreamMessage
	deliveryCount int64
	acked         string
	deadLettered  string
}

func (f *streamFake) EnsureGroup(context.Context) error { return nil }
func (f *streamFake) Publish(_ context.Context, message StreamMessage) (string, error) {
	if f.publishErr != nil {
		return "", f.publishErr
	}
	f.published = append(f.published, message)
	return "1-0", nil
}
func (f *streamFake) Read(context.Context, int, time.Duration) ([]StreamMessage, error) {
	return append([]StreamMessage(nil), f.read...), nil
}
func (f *streamFake) Reclaim(context.Context, time.Duration, int) ([]StreamMessage, error) {
	return append([]StreamMessage(nil), f.reclaimed...), nil
}
func (f *streamFake) DeliveryCount(context.Context, string) (int64, error) {
	return f.deliveryCount, nil
}
func (f *streamFake) Ack(_ context.Context, id string) error { f.acked = id; return nil }
func (f *streamFake) DeadLetter(_ context.Context, message StreamMessage, _ string) error {
	f.deadLettered = message.ID
	return nil
}
func (f *streamFake) PendingCount(context.Context) (int64, error) { return 0, nil }

type processorFake struct {
	processErr  error
	processed   int
	failed      int
	sawCanceled bool
}

func (f *processorFake) Process(ctx context.Context, _ StreamMessage) error {
	f.processed++
	f.sawCanceled = ctx.Err() != nil
	return f.processErr
}
func (f *processorFake) Fail(context.Context, StreamMessage) error { f.failed++; return nil }

type loaderFake struct{ snapshot VersionSnapshot }

func (f *loaderFake) LoadVersion(context.Context, string) (VersionSnapshot, error) {
	return f.snapshot, nil
}

type indexFake struct {
	bulkErr    error
	checkErr   error
	count      int64
	bulkCalls  int
	checkCalls int
	chunks     []IndexChunk
}

func (f *indexFake) EnsureIndex(context.Context) error { return nil }
func (f *indexFake) BulkUpsert(_ context.Context, chunks []IndexChunk, _ int) error {
	f.bulkCalls++
	f.chunks = append([]IndexChunk(nil), chunks...)
	return f.bulkErr
}

type embeddingFake struct {
	dimension int
	vectors   [][]float32
	err       error
	inputs    []string
}

func (f *embeddingFake) Embed(_ context.Context, inputs []string) ([][]float32, error) {
	f.inputs = append(f.inputs, inputs...)
	return f.vectors, f.err
}

func (f *embeddingFake) Dimension() int                                    { return f.dimension }
func (f *indexFake) CountByVersion(context.Context, string) (int64, error) { return f.count, nil }
func (f *indexFake) CheckChunkIDs(context.Context, string, []string) error {
	f.checkCalls++
	return f.checkErr
}

type activatorFake struct {
	version       fact.DocumentVersion
	activateErr   error
	activateCalls int
}

func (f *activatorFake) GetVersion(context.Context, string) (fact.DocumentVersion, error) {
	return f.version, nil
}
func (f *activatorFake) ActivateVersion(context.Context, string, string) error {
	f.activateCalls++
	return f.activateErr
}
func (f *activatorFake) FailPendingVersion(context.Context, string, string) error {
	f.version.Status = fact.VersionFailed
	return nil
}
