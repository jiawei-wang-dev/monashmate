package embedding

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestSiliconFlowBGEM3RealProvider(t *testing.T) {
	apiKey := os.Getenv("SILICONFLOW_API_KEY")
	if apiKey == "" {
		t.Skip("SILICONFLOW_API_KEY is not set; real BGE-M3 provider test not run")
	}
	provider, err := NewOpenAICompatible(OpenAICompatibleConfig{
		BaseURL: "https://api.siliconflow.cn/v1", APIKey: apiKey,
		Model: "BAAI/bge-m3", Dimension: 1024, Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	vectors, err := provider.Embed(ctx, []string{"蒙纳士大学选课规定", "校园安全应急电话"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 2 || len(vectors[0]) != 1024 || len(vectors[1]) != 1024 {
		t.Fatalf("real provider dimensions = %d/%d/%d", len(vectors), len(vectors[0]), len(vectors[1]))
	}
}
