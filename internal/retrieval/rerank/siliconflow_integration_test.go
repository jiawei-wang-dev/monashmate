package rerank

import (
	"context"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSiliconFlowRerankerRealProvider(t *testing.T) {
	if os.Getenv("WATCHOPS_RERANK_REAL_SMOKE") != "1" {
		t.Skip("real reranker smoke test requires WATCHOPS_RERANK_REAL_SMOKE=1")
	}
	apiKey := strings.TrimSpace(os.Getenv("SILICONFLOW_API_KEY"))
	if apiKey == "" {
		t.Skip("SILICONFLOW_API_KEY is not set")
	}

	ranker, err := NewExternal(ExternalConfig{
		BaseURL: "https://api.siliconflow.cn/v1",
		APIKey:  apiKey,
		Model:   "BAAI/bge-reranker-v2-m3",
		Timeout: 20 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	candidates := []Candidate{
		{ID: "luggage-policy", Content: "学生宿舍行李寄存需登记并妥善保管贵重物品。"},
		{ID: "flood-safety", Content: "暴雨期间避免进入积水区域并关注校园应急通知。"},
		{ID: "proposal-defense", Content: "研究生开题答辩按学院分组和通知时间参加。"},
		{ID: "mental-health", Content: "心理测评操作说明和登录流程。"},
		{ID: "campus-access", Content: "校门出入管理和值班安排。"},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	started := time.Now()
	results, err := ranker.Rerank(ctx, "宿舍行李寄存有什么要求？", candidates, len(candidates))
	latency := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != len(candidates) {
		t.Fatalf("results=%d want=%d", len(results), len(candidates))
	}
	seen := make(map[string]struct{}, len(results))
	for _, result := range results {
		if math.IsNaN(result.Score) || math.IsInf(result.Score, 0) {
			t.Fatalf("candidate %q returned a non-finite score", result.Candidate.ID)
		}
		seen[result.Candidate.ID] = struct{}{}
	}
	if len(seen) != len(candidates) {
		t.Fatalf("unique result candidates=%d want=%d", len(seen), len(candidates))
	}
	stats := ranker.Snapshot()
	if stats.Calls != 1 || stats.Successes != 1 || stats.Failures != 0 {
		t.Fatalf("stats=%#v", stats)
	}
	t.Logf("RERANK_REAL_SMOKE model=BAAI/bge-reranker-v2-m3 requests=%d results=%d latency=%s input_tokens=%d output_tokens=%d trace_id_present=%t top_candidate=%s top_score=%.6f",
		stats.Calls, len(results), latency, stats.InputTokens, stats.OutputTokens,
		stats.LastTraceID != "", results[0].Candidate.ID, results[0].Score)
}
