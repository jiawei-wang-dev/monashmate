package conversation

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
	"github.com/redis/go-redis/v9"
)

var ErrNotFound = errors.New("campus conversation not found")

type Summary struct {
	SessionID    string    `json:"session_id"`
	Title        string    `json:"title"`
	MessageCount int64     `json:"message_count"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Service struct {
	client *redis.Client
	ttl    time.Duration
	focus  session.Store
}

func New(client *redis.Client, ttl time.Duration) (*Service, error) {
	if client == nil || ttl <= 0 {
		return nil, errors.New("redis client and positive TTL are required")
	}
	focus, err := session.NewRedisStore(client, ttl)
	if err != nil {
		return nil, err
	}
	return &Service{client: client, ttl: ttl, focus: focus}, nil
}

func (s *Service) Append(ctx context.Context, userID, sessionID, query string, response any) error {
	userID, sessionID, query = strings.TrimSpace(userID), strings.TrimSpace(sessionID), strings.TrimSpace(query)
	if userID == "" || sessionID == "" || query == "" {
		return errors.New("user, session, and query are required")
	}
	user, err := json.Marshal(map[string]any{"role": "user", "content": query})
	if err != nil {
		return err
	}
	responseJSON, err := json.Marshal(response)
	if err != nil {
		return err
	}
	var value map[string]any
	if err := json.Unmarshal(responseJSON, &value); err != nil {
		return err
	}
	value["role"], value["content"], value["query"] = "assistant", value["answer"], query
	delete(value, "answer")
	assistant, err := json.Marshal(value)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	messages, metadata, index := s.keys(userID, sessionID)
	pipe := s.client.TxPipeline()
	pipe.RPush(ctx, messages, user, assistant)
	pipe.HSet(ctx, metadata, "session_id", sessionID, "title", truncate(query, 60), "updated_at", now.Format(time.RFC3339Nano))
	pipe.Expire(ctx, messages, s.ttl)
	pipe.Expire(ctx, metadata, s.ttl)
	pipe.ZAdd(ctx, index, redis.Z{Score: float64(now.UnixMilli()), Member: sessionID})
	pipe.Expire(ctx, index, s.ttl)
	_, err = pipe.Exec(ctx)
	return err
}

func (s *Service) List(ctx context.Context, userID string, limit int64) ([]Summary, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	_, _, index := s.keys(userID, "")
	ids, err := s.client.ZRevRange(ctx, index, 0, limit-1).Result()
	if err != nil {
		return nil, err
	}
	result := make([]Summary, 0, len(ids))
	for _, id := range ids {
		messages, metadata, _ := s.keys(userID, id)
		values, err := s.client.HMGet(ctx, metadata, "title", "updated_at").Result()
		if err != nil {
			return nil, err
		}
		count, err := s.client.LLen(ctx, messages).Result()
		if err != nil {
			return nil, err
		}
		if count == 0 {
			continue
		}
		summary := Summary{SessionID: id, MessageCount: count}
		if len(values) > 0 && values[0] != nil {
			summary.Title = fmt.Sprint(values[0])
		}
		if len(values) > 1 && values[1] != nil {
			summary.UpdatedAt, _ = time.Parse(time.RFC3339Nano, fmt.Sprint(values[1]))
		}
		result = append(result, summary)
	}
	return result, nil
}

func (s *Service) History(ctx context.Context, userID, sessionID string) ([]json.RawMessage, error) {
	messages, _, _ := s.keys(userID, sessionID)
	values, err := s.client.LRange(ctx, messages, 0, -1).Result()
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return nil, ErrNotFound
	}
	result := make([]json.RawMessage, 0, len(values))
	for _, value := range values {
		result = append(result, json.RawMessage(value))
	}
	return result, nil
}

func (s *Service) Delete(ctx context.Context, userID, sessionID string) error {
	userID, sessionID = strings.TrimSpace(userID), strings.TrimSpace(sessionID)
	if err := s.focus.Clear(ctx, sessionID, userID); err != nil && !errors.Is(err, session.ErrNotFound) {
		return err
	}
	messages, metadata, index := s.keys(userID, sessionID)
	pipe := s.client.TxPipeline()
	pipe.Del(ctx, messages, metadata)
	pipe.ZRem(ctx, index, sessionID)
	_, err := pipe.Exec(ctx)
	return err
}

func (s *Service) keys(userID, sessionID string) (string, string, string) {
	user := base64.RawURLEncoding.EncodeToString([]byte(strings.TrimSpace(userID)))
	session := base64.RawURLEncoding.EncodeToString([]byte(strings.TrimSpace(sessionID)))
	base := "campus:conversation:" + user + ":" + session
	return base + ":messages", base + ":metadata", "campus:conversations:" + user
}

func truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}
