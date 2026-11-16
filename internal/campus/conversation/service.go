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

var ErrInvalidArgument = errors.New("invalid conversation argument")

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
	_, err = s.client.Eval(ctx, `
		if redis.call('HEXISTS',KEYS[2],'total_messages')==0 then
			redis.call('HSET',KEYS[2],'total_messages',redis.call('LLEN',KEYS[1]))
		end
		redis.call('RPUSH',KEYS[1],ARGV[1],ARGV[2])
		redis.call('LTRIM',KEYS[1],-tonumber(ARGV[7]),-1)
		redis.call('HINCRBY',KEYS[2],'total_messages',2)
		redis.call('HSET',KEYS[2],'session_id',ARGV[3],'title',ARGV[4],'updated_at',ARGV[5])
		redis.call('EXPIRE',KEYS[1],ARGV[6])
		redis.call('EXPIRE',KEYS[2],ARGV[6])
		redis.call('ZADD',KEYS[3],ARGV[8],ARGV[3])
		redis.call('EXPIRE',KEYS[3],ARGV[6])
		return 1
	`, []string{messages, metadata, index}, string(user), string(assistant), sessionID, truncate(query, 60), now.Format(time.RFC3339Nano),
		int64(s.ttl.Seconds()), maxStoredMessages, now.UnixMilli()).Result()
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
	page, err := s.HistoryPage(ctx, userID, sessionID, 0, maxHistoryPage)
	return page.Messages, err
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
