package publishing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

type VersionProcessor interface {
	Process(context.Context, StreamMessage) error
	Fail(context.Context, StreamMessage) error
}

type Worker struct {
	stream    Stream
	outbox    OutboxStore
	processor VersionProcessor
	config    Config
	logger    *slog.Logger
	now       func() time.Time
}

func NewWorker(
	stream Stream,
	outbox OutboxStore,
	processor VersionProcessor,
	config Config,
	logger *slog.Logger,
) (*Worker, error) {
	if stream == nil || outbox == nil || processor == nil {
		return nil, fmt.Errorf("%w: stream, outbox store, and processor are required", ErrInvalidArgument)
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Worker{stream: stream, outbox: outbox, processor: processor, config: config, logger: logger, now: time.Now}, nil
}

func (w *Worker) Run(ctx context.Context) error {
	if err := w.ensureGroup(ctx); err != nil {
		return err
	}
	attempt := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		err := w.RunOnce(ctx)
		if err != nil {
			attempt++
			w.logger.Error("campus index worker iteration failed", "error", err, "attempt", attempt)
			if !waitContext(ctx, retryBackoff(w.config.BaseBackoff, w.config.MaxBackoff, attempt)) {
				return nil
			}
			continue
		}
		attempt = 0
	}
}

func (w *Worker) ensureGroup(ctx context.Context) error {
	for attempt := 1; ; attempt++ {
		if err := w.stream.EnsureGroup(ctx); err == nil {
			return nil
		} else if ctx.Err() != nil {
			return nil
		} else {
			w.logger.Warn("campus Redis consumer group is unavailable", "attempt", attempt, "error", err)
		}
		if !waitContext(ctx, retryBackoff(w.config.BaseBackoff, w.config.MaxBackoff, attempt)) {
			return nil
		}
	}
}

func (w *Worker) RunOnce(ctx context.Context) error {
	messages, err := w.stream.Reclaim(ctx, w.config.ClaimIdle, w.config.WorkerBatchSize)
	if err != nil {
		return err
	}
	if len(messages) == 0 {
		messages, err = w.stream.Read(ctx, w.config.WorkerBatchSize, w.config.WorkerBlock)
		if err != nil {
			return err
		}
	}
	var result error
	for _, message := range messages {
		processingContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.config.ShutdownTimeout)
		err := w.handle(processingContext, message)
		cancel()
		if err != nil {
			result = errors.Join(result, err)
		}
	}
	if count, err := w.stream.PendingCount(ctx); err == nil {
		metrics.SetCampusStreamPending(count)
	}
	return result
}

func (w *Worker) handle(ctx context.Context, message StreamMessage) error {
	started := time.Now()
	deliveryCount, err := w.stream.DeliveryCount(ctx, message.ID)
	if err != nil {
		return err
	}
	err = w.processor.Process(ctx, message)
	if err == nil {
		if err := w.stream.Ack(ctx, message.ID); err != nil {
			return err
		}
		if err := w.outbox.MarkProcessed(ctx, message.EventID, w.now().UTC()); err != nil {
			return err
		}
		metrics.ObserveCampusIndexTask("success")
		w.logger.Info("campus index job completed",
			"event_id", message.EventID, "document_id", message.DocumentID,
			"version_id", message.VersionID, "department_id", message.DepartmentID,
			"delivery_count", deliveryCount, "duration", time.Since(started))
		return nil
	}

	terminal := errors.Is(err, ErrStaleJob) || deliveryCount >= int64(w.config.MaxAttempts)
	if !terminal {
		metrics.IncCampusIndexRetry()
		metrics.ObserveCampusIndexTask("retry")
		w.logger.Warn("campus index job will be retried",
			"event_id", message.EventID, "document_id", message.DocumentID,
			"version_id", message.VersionID, "department_id", message.DepartmentID,
			"delivery_count", deliveryCount, "error", err, "duration", time.Since(started))
		return nil
	}
	if !errors.Is(err, ErrStaleJob) {
		if failErr := w.processor.Fail(ctx, message); failErr != nil {
			return errors.Join(err, failErr)
		}
	}
	if dlqErr := w.stream.DeadLetter(ctx, message, err.Error()); dlqErr != nil {
		return errors.Join(err, dlqErr)
	}
	if ackErr := w.stream.Ack(ctx, message.ID); ackErr != nil {
		return errors.Join(err, ackErr)
	}
	if markErr := w.outbox.MarkFailed(ctx, message.EventID, err.Error()); markErr != nil {
		return errors.Join(err, markErr)
	}
	metrics.ObserveCampusIndexTask("failed")
	w.logger.Error("campus index job moved to dead letter",
		"event_id", message.EventID, "document_id", message.DocumentID,
		"version_id", message.VersionID, "department_id", message.DepartmentID,
		"delivery_count", deliveryCount, "error", err, "duration", time.Since(started))
	return nil
}

var _ VersionProcessor = (*Processor)(nil)
