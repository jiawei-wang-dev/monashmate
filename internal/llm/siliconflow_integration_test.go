package llm

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
)

func TestSiliconFlowRealChatProvider(t *testing.T) {
	if os.Getenv("WATCHOPS_LLM_REAL_SMOKE") != "1" {
		t.Skip("real LLM smoke test requires WATCHOPS_LLM_REAL_SMOKE=1")
	}
	apiKey := strings.TrimSpace(os.Getenv("SILICONFLOW_API_KEY"))
	if apiKey == "" {
		t.Fatal("SILICONFLOW_API_KEY is required")
	}
	const modelName = "Qwen/Qwen3.8-27B"
	provider, err := NewOpenAICompatible(context.Background(), Config{
		Provider: "openai_compatible", BaseURL: "https://api.siliconflow.cn/v1",
		APIKey: apiKey, Model: modelName, Temperature: 0.1, MaxTokens: 256, Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatible() error = %v", err)
	}

	started := time.Now()
	response, err := provider.Generate(context.Background(), []*schema.Message{
		schema.SystemMessage("你是一名谨慎的中文校园行政助手。"),
		schema.UserMessage("请用三句话解释行政通知中的办理截止日期应该如何核对。"),
	})
	latency := time.Since(started)
	if err != nil {
		t.Fatalf("real provider request failed: %v", err)
	}
	if response == nil || strings.TrimSpace(response.Content) == "" {
		t.Fatal("real provider returned empty content")
	}
	snapshot := provider.Snapshot()
	if snapshot.Calls != 1 || snapshot.Succeeded != 1 || snapshot.Failed != 0 || snapshot.TotalTokens <= 0 {
		t.Fatalf("unexpected provider snapshot: %#v", snapshot)
	}
	t.Logf("provider=SiliconFlow model=%s requests=%d input_tokens=%d output_tokens=%d total_tokens=%d latency=%s",
		modelName, snapshot.Calls, snapshot.PromptTokens, snapshot.CompletionTokens, snapshot.TotalTokens, latency)
}
