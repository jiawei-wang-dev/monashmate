package llm

import (
	"context"
	"sync"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// Mock 为 Agent 和 Graph 测试提供确定性 ToolCallingChatModel，不会产生网络 I/O。
type Mock struct {
	mu       sync.Mutex
	Response *schema.Message
	Err      error
	Delay    time.Duration
	Calls    int
	Tools    []*schema.ToolInfo
}

var _ model.ToolCallingChatModel = (*Mock)(nil)

func (m *Mock) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	if m.Delay > 0 {
		timer := time.NewTimer(m.Delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Calls++
	return m.Response, m.Err
}

func (m *Mock) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	response, err := m.Generate(ctx, input, opts...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderFromArray([]*schema.Message{response}), nil
}

func (m *Mock) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bound := &Mock{Response: m.Response, Err: m.Err, Delay: m.Delay}
	bound.Tools = append([]*schema.ToolInfo(nil), tools...)
	return bound, nil
}
