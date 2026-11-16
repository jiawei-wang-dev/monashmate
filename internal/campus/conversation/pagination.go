package conversation

import (
	"context"
	"encoding/json"
	"strconv"
)

const maxStoredMessages = 2000
const maxHistoryPage = 100

type HistoryPage struct {
	Messages         []json.RawMessage `json:"messages"`
	NextBefore       int64             `json:"next_before"`
	HasMore          bool              `json:"has_more"`
	RetentionSeconds int64             `json:"retention_seconds"`
	MaxMessages      int               `json:"max_messages"`
}

func (s *Service) HistoryPage(ctx context.Context, userID, sessionID string, before int64, limit int) (HistoryPage, error) {
	if before < 0 {
		return HistoryPage{}, ErrInvalidArgument
	}
	if limit <= 0 || limit > maxHistoryPage {
		limit = maxHistoryPage
	}
	messages, metadata, _ := s.keys(userID, sessionID)
	result, err := s.client.Eval(ctx, `
		local length=redis.call('LLEN',KEYS[1])
		if length==0 then return {} end
		local total=tonumber(redis.call('HGET',KEYS[2],'total_messages')) or length
		local earliest=total-length
		local finish=tonumber(ARGV[1])
		if finish==0 or finish>total then finish=total end
		local start=math.max(earliest,finish-tonumber(ARGV[2]))
		local items={}
		if finish>earliest then items=redis.call('LRANGE',KEYS[1],start-earliest,finish-earliest-1) end
		local more=0
		if start>earliest then more=start end
		return {tostring(more),items}
	`, []string{messages, metadata}, before, limit).Slice()
	if err != nil {
		return HistoryPage{}, err
	}
	if len(result) == 0 {
		return HistoryPage{}, ErrNotFound
	}
	cursor, err := strconv.ParseInt(result[0].(string), 10, 64)
	if err != nil {
		return HistoryPage{}, err
	}
	page := HistoryPage{Messages: []json.RawMessage{}, NextBefore: cursor, HasMore: cursor > 0, RetentionSeconds: int64(s.ttl.Seconds()), MaxMessages: maxStoredMessages}
	for _, raw := range result[1].([]interface{}) {
		page.Messages = append(page.Messages, json.RawMessage(raw.(string)))
	}
	return page, nil
}
