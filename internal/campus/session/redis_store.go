package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"github.com/redis/go-redis/v9"
)

const (
	ownerField   = "owner"
	versionField = "version"
	dataField    = "data"
)

type RedisStore struct {
	client *redis.Client
	ttl    time.Duration
	now    func() time.Time
}

func NewRedisStore(client *redis.Client, ttl time.Duration) (*RedisStore, error) {
	if client == nil || ttl <= 0 {
		return nil, fmt.Errorf("%w: Redis client and positive TTL are required", ErrInvalidArgument)
	}
	return &RedisStore{client: client, ttl: ttl, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (s *RedisStore) Load(ctx context.Context, sessionID, userID string) (Focus, error) {
	started := time.Now()
	values, err := s.client.HGetAll(ctx, focusKey(sessionID)).Result()
	if err != nil {
		metrics.ObserveCampusSessionLoad("error", time.Since(started))
		return Focus{}, fmt.Errorf("%w: load focus: %v", ErrUnavailable, err)
	}
	if len(values) == 0 || values[ownerField] != strings.TrimSpace(userID) {
		metrics.ObserveCampusSessionLoad("miss", time.Since(started))
		return Focus{}, ErrNotFound
	}
	var focus Focus
	if err := json.Unmarshal([]byte(values[dataField]), &focus); err != nil {
		metrics.ObserveCampusSessionLoad("error", time.Since(started))
		return Focus{}, fmt.Errorf("%w: decode focus", ErrCorrupt)
	}
	if focus.UserID != userID || focus.SessionID != sessionID {
		return Focus{}, fmt.Errorf("%w: stored ownership mismatch", ErrCorrupt)
	}
	metrics.ObserveCampusSessionLoad("hit", time.Since(started))
	return cloneFocus(focus), nil
}

func (s *RedisStore) Save(ctx context.Context, focus Focus) (Focus, error) {
	if err := focus.Validate(); err != nil {
		return Focus{}, err
	}
	key := focusKey(focus.SessionID)
	var saved Focus
	err := s.client.Watch(ctx, func(tx *redis.Tx) error {
		values, err := tx.HMGet(ctx, key, ownerField, versionField).Result()
		if err != nil {
			return err
		}
		currentVersion := int64(0)
		if values[0] != nil && values[0].(string) != focus.UserID {
			return ErrNotFound
		}
		if values[1] != nil {
			currentVersion, err = strconv.ParseInt(values[1].(string), 10, 64)
			if err != nil {
				return ErrCorrupt
			}
		}
		if currentVersion != focus.Version {
			return ErrVersionConflict
		}
		saved = cloneFocus(focus)
		saved.Version = currentVersion + 1
		saved.LastUpdatedAt = s.now()
		encoded, err := json.Marshal(saved)
		if err != nil {
			return fmt.Errorf("encode focus: %w", err)
		}
		_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
			pipe.HSet(ctx, key, ownerField, saved.UserID, versionField, saved.Version, dataField, encoded)
			pipe.Expire(ctx, key, s.ttl)
			return nil
		})
		return err
	}, key)
	if errors.Is(err, redis.TxFailedErr) || errors.Is(err, ErrVersionConflict) {
		metrics.ObserveCampusSessionConflict()
		return Focus{}, ErrVersionConflict
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrCorrupt) {
		return Focus{}, err
	}
	if err != nil {
		return Focus{}, fmt.Errorf("%w: save focus: %v", ErrUnavailable, err)
	}
	return saved, nil
}

func (s *RedisStore) Clear(ctx context.Context, sessionID, userID string) error {
	key := focusKey(sessionID)
	return s.client.Watch(ctx, func(tx *redis.Tx) error {
		owner, err := tx.HGet(ctx, key, ownerField).Result()
		if errors.Is(err, redis.Nil) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("%w: read focus owner", ErrUnavailable)
		}
		if owner != userID {
			return ErrNotFound
		}
		_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
			pipe.Del(ctx, key)
			return nil
		})
		return err
	}, key)
}

func focusKey(sessionID string) string {
	return "campus:session_focus:" + strings.TrimSpace(sessionID)
}

var _ Store = (*RedisStore)(nil)
