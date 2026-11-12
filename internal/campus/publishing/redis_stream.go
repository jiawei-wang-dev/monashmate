package publishing

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/redis/go-redis/v9"
)

type RedisStream struct {
	client        *redis.Client
	stream        string
	deadLetter    string
	consumerGroup string
	consumerName  string
}

func NewRedisStream(client *redis.Client, config Config) (*RedisStream, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: Redis client is required", ErrInvalidArgument)
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	return &RedisStream{
		client: client, stream: config.StreamKey, deadLetter: config.DeadLetterKey,
		consumerGroup: config.ConsumerGroup, consumerName: config.ConsumerName,
	}, nil
}

func (s *RedisStream) EnsureGroup(ctx context.Context) error {
	err := s.client.XGroupCreateMkStream(ctx, s.stream, s.consumerGroup, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return unavailable("create Redis consumer group", err)
	}
	return nil
}

func (s *RedisStream) Publish(ctx context.Context, message StreamMessage) (string, error) {
	if err := message.Validate(); err != nil {
		return "", err
	}
	id, err := s.client.XAdd(ctx, &redis.XAddArgs{
		Stream: s.stream,
		Values: streamValues(message),
	}).Result()
	if err != nil {
		return "", unavailable("publish Redis stream message", err)
	}
	return id, nil
}

func (s *RedisStream) Read(ctx context.Context, count int, block time.Duration) ([]StreamMessage, error) {
	streams, err := s.client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group: s.consumerGroup, Consumer: s.consumerName,
		Streams: []string{s.stream, ">"}, Count: int64(count), Block: block,
	}).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable("read Redis stream group", err)
	}
	return decodeStreams(streams)
}

func (s *RedisStream) Reclaim(ctx context.Context, idle time.Duration, count int) ([]StreamMessage, error) {
	messages, _, err := s.client.XAutoClaim(ctx, &redis.XAutoClaimArgs{
		Stream: s.stream, Group: s.consumerGroup, Consumer: s.consumerName,
		MinIdle: idle, Start: "0-0", Count: int64(count),
	}).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable("reclaim Redis stream messages", err)
	}
	result := make([]StreamMessage, 0, len(messages))
	for _, message := range messages {
		decoded, err := decodeMessage(message)
		if err != nil {
			return nil, err
		}
		result = append(result, decoded)
	}
	return result, nil
}

func (s *RedisStream) DeliveryCount(ctx context.Context, id string) (int64, error) {
	entries, err := s.client.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: s.stream, Group: s.consumerGroup, Start: id, End: id, Count: 1,
	}).Result()
	if err != nil {
		return 0, unavailable("read Redis delivery count", err)
	}
	if len(entries) != 1 || entries[0].ID != id {
		return 0, fmt.Errorf("%w: pending stream message %s not found", ErrUnavailable, id)
	}
	return entries[0].RetryCount, nil
}

func (s *RedisStream) Ack(ctx context.Context, id string) error {
	count, err := s.client.XAck(ctx, s.stream, s.consumerGroup, id).Result()
	if err != nil {
		return unavailable("ack Redis stream message", err)
	}
	if count != 1 {
		return fmt.Errorf("%w: acked %d Redis messages for %s", ErrUnavailable, count, id)
	}
	return nil
}

func (s *RedisStream) DeadLetter(ctx context.Context, message StreamMessage, reason string) error {
	values := streamValues(message)
	values["source_message_id"] = message.ID
	values["last_error"] = truncateError(reason)
	if _, err := s.client.XAdd(ctx, &redis.XAddArgs{Stream: s.deadLetter, Values: values}).Result(); err != nil {
		return unavailable("publish dead-letter stream message", err)
	}
	return nil
}

func (s *RedisStream) PendingCount(ctx context.Context) (int64, error) {
	value, err := s.client.XPending(ctx, s.stream, s.consumerGroup).Result()
	if err != nil {
		return 0, unavailable("read Redis pending count", err)
	}
	return value.Count, nil
}

func streamValues(message StreamMessage) map[string]any {
	return map[string]any{
		"event_id": message.EventID, "event_type": message.EventType,
		"version_id": message.VersionID, "document_id": message.DocumentID,
		"department_id": string(message.DepartmentID), "attempt": message.Attempt,
		"trace_id": message.TraceID,
	}
}

func decodeStreams(streams []redis.XStream) ([]StreamMessage, error) {
	var result []StreamMessage
	for _, stream := range streams {
		for _, message := range stream.Messages {
			decoded, err := decodeMessage(message)
			if err != nil {
				return nil, err
			}
			result = append(result, decoded)
		}
	}
	return result, nil
}

func decodeMessage(message redis.XMessage) (StreamMessage, error) {
	value := StreamMessage{
		ID: message.ID, EventID: stringValue(message.Values, "event_id"),
		EventType:    stringValue(message.Values, "event_type"),
		VersionID:    stringValue(message.Values, "version_id"),
		DocumentID:   stringValue(message.Values, "document_id"),
		DepartmentID: fact.ResolveDepartmentKey(stringValue(message.Values, "department_id")),
		TraceID:      stringValue(message.Values, "trace_id"),
	}
	attempt, err := strconv.Atoi(stringValue(message.Values, "attempt"))
	if err != nil {
		return StreamMessage{}, fmt.Errorf("%w: invalid stream attempt: %v", ErrInvalidArgument, err)
	}
	value.Attempt = attempt
	if err := value.Validate(); err != nil {
		return StreamMessage{}, err
	}
	return value, nil
}

func stringValue(values map[string]any, key string) string {
	value, ok := values[key]
	if !ok || value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

var _ Stream = (*RedisStream)(nil)
