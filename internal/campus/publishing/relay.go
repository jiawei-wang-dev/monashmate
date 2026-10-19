package publishing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

type Relay struct {
	store  OutboxStore
	stream Stream
	config Config
	logger *slog.Logger
	now    func() time.Time
}

func NewRelay(store OutboxStore, stream Stream, config Config, logger *slog.Logger) (*Relay, error) {
	if store == nil || stream == nil {
		return nil, fmt.Errorf("%w: outbox store and stream are required", ErrInvalidArgument)
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Relay{store: store, stream: stream, config: config, logger: logger, now: time.Now}, nil
}

func (r *Relay) Run(ctx context.Context) error {
	attempt := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		err := r.RunOnce(ctx)
		if err != nil {
			attempt++
			r.logger.Error("campus outbox relay iteration failed", "error", err, "attempt", attempt)
			if !waitContext(ctx, retryBackoff(r.config.BaseBackoff, r.config.MaxBackoff, attempt)) {
				return nil
			}
			continue
		}
		attempt = 0
		if !waitContext(ctx, r.config.RelayPoll) {
			return nil
		}
	}
}

func (r *Relay) RunOnce(ctx context.Context) error {
	now := r.now().UTC()
	events, err := r.store.Claim(ctx, now, r.config.RelayBatchSize, r.config.MaxAttempts, r.config.ClaimIdle)
	if err != nil {
		return err
	}
	var result error
	for _, event := range events {
		payload, err := fact.DecodeDocumentVersionIndexRequested(event.Payload)
		if err != nil || event.AggregateID != payload.VersionID {
			if err == nil {
				err = fmt.Errorf("%w: aggregate and payload version differ", ErrInvalidArgument)
			}
			if markErr := r.store.MarkFailed(ctx, event.ID, err.Error()); markErr != nil {
				result = errors.Join(result, err, markErr)
			} else {
				result = errors.Join(result, err)
			}
			continue
		}
		message := StreamMessage{
			EventID: event.ID, EventType: event.EventType, VersionID: payload.VersionID,
			DocumentID: payload.DocumentID, DepartmentID: payload.DepartmentID,
			Attempt: event.Attempts, TraceID: observability.TraceID(ctx),
		}
		streamID, err := r.stream.Publish(ctx, message)
		if err != nil {
			if event.Attempts >= r.config.MaxAttempts {
				if markErr := r.store.MarkFailed(ctx, event.ID, err.Error()); markErr != nil {
					result = errors.Join(result, err, markErr)
				} else {
					result = errors.Join(result, err)
				}
			} else {
				next := now.Add(retryBackoff(r.config.BaseBackoff, r.config.MaxBackoff, event.Attempts))
				if retryErr := r.store.Retry(ctx, event.ID, next, err.Error()); retryErr != nil {
					result = errors.Join(result, err, retryErr)
				} else {
					result = errors.Join(result, err)
				}
			}
			r.logger.Warn("campus outbox publish failed",
				"event_id", event.ID, "document_id", payload.DocumentID,
				"version_id", payload.VersionID, "department_id", payload.DepartmentID,
				"attempt", event.Attempts, "error", err)
			continue
		}
		r.logger.Info("campus outbox event published",
			"event_id", event.ID, "stream_message_id", streamID,
			"document_id", payload.DocumentID, "version_id", payload.VersionID,
			"department_id", payload.DepartmentID, "attempt", event.Attempts)
	}
	if counts, err := r.store.CountByStatus(ctx); err == nil {
		metrics.SetCampusOutbox(string(fact.OutboxPending), counts[fact.OutboxPending])
		metrics.SetCampusOutbox(string(fact.OutboxFailed), counts[fact.OutboxFailed])
	}
	return result
}

func waitContext(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
