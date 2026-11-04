package ingestion

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	campusretrieval "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	campusevaluation "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval/evaluation"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
)

type observedRealEmbedding struct {
	provider embedding.Provider
	calls    int
	failures int
	latency  []time.Duration
}

func (p *observedRealEmbedding) Dimension() int { return p.provider.Dimension() }

func (p *observedRealEmbedding) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	started := time.Now()
	vectors, err := p.provider.Embed(ctx, inputs)
	p.calls++
	p.latency = append(p.latency, time.Since(started))
	if err != nil {
		p.failures++
	}
	return vectors, err
}

func runSiliconFlowEmbeddingGate(t *testing.T, esClient elasticsearchplatform.Executor,
	loader *publishing.MySQLStore, facts *fact.Service, results []Result,
	cases []campusevaluation.Case, suffix, apiKey string,
) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	indexName := "monashmate-campus-chunks-v3-bge-m3-test-" + suffix
	t.Cleanup(func() {
		response, err := esClient.Do(context.Background(), elasticsearchplatform.Request{Method: http.MethodDelete, Path: "/" + indexName})
		if err == nil {
			response.Body.Close()
		}
	})
	indexStore, err := publishing.NewElasticsearchStoreWithVector(esClient, indexName, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if err := indexStore.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}
	provider, err := embedding.NewOpenAICompatible(embedding.OpenAICompatibleConfig{
		BaseURL: "https://api.siliconflow.cn/v1", APIKey: apiKey,
		Model: "BAAI/bge-m3", Dimension: 1024, Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	observed := &observedRealEmbedding{provider: provider}
	rebuilder, err := publishing.NewRebuilder(loader, indexStore, observed,
		publishing.EmbeddingOptions{Model: "BAAI/bge-m3", Dimension: 1024, BatchSize: 32}, 100)
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		for _, result := range results {
			if err := rebuilder.RebuildVersion(ctx, result.VersionID); err != nil {
				t.Fatalf("real BGE-M3 rebuild %s pass %d: %v", result.VersionID, pass+1, err)
			}
		}
	}
	total, err := indexStore.CountAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	matching, err := indexStore.CountByEmbeddingMetadata(ctx, "BAAI/bge-m3", 1024, publishing.EmbeddingInputVersionV1)
	if err != nil {
		t.Fatal(err)
	}
	if total != 34 || matching != 34 {
		t.Fatalf("real BGE-M3 index total=%d matching_metadata=%d, want 34/34", total, matching)
	}
	candidates, err := campusretrieval.NewElasticsearchStore(esClient, indexName, "BAAI/bge-m3", 1024)
	if err != nil {
		t.Fatal(err)
	}
	composite, err := rerank.NewComposite(nil, rerank.NewRuleBased())
	if err != nil {
		t.Fatal(err)
	}
	experiments := []struct {
		name   string
		mode   campusretrieval.Mode
		ranker rerank.Reranker
	}{
		{name: "bm25", mode: campusretrieval.ModeBM25},
		{name: "dense", mode: campusretrieval.ModeDense},
		{name: "hybrid_pre_rerank", mode: campusretrieval.ModeHybrid},
		{name: "hybrid_rerank", mode: campusretrieval.ModeHybrid, ranker: composite},
	}
	for _, experiment := range experiments {
		service, err := campusretrieval.NewService(candidates, facts, observed, experiment.ranker,
			campusretrieval.Config{Mode: experiment.mode, BM25TopK: 20, DenseTopK: 20, FusionTopK: 30,
				RerankTopK: 20, FinalTopN: 5, RRFK: 60, EmbeddingModel: "BAAI/bge-m3", EmbeddingDimension: 1024})
		if err != nil {
			t.Fatal(err)
		}
		caseResults := make(map[string][]campusretrieval.Result, len(cases))
		latencies := make([]time.Duration, 0, len(cases))
		for _, item := range cases {
			started := time.Now()
			response, err := service.Retrieve(ctx, campusretrieval.Request{Query: item.Query,
				AllowedDepartments: []fact.DepartmentID{item.DepartmentID}, AsOf: time.Now().UTC(), Mode: experiment.mode})
			latencies = append(latencies, time.Since(started))
			if err != nil {
				t.Fatalf("real BGE-M3 %s case %s: %v", experiment.name, item.ID, err)
			}
			caseResults[item.ID] = response.Results
		}
		metrics := campusevaluation.Calculate(cases, caseResults)
		t.Logf("REAL BGE-M3 %s metrics=%+v retrieval_latency=%s", experiment.name, metrics, durationSummary(latencies))
	}
	if observed.calls == 0 || observed.failures != 0 {
		t.Fatalf("real BGE-M3 provider calls=%d failures=%d", observed.calls, observed.failures)
	}
	t.Logf("REAL BGE-M3 corpus=7 documents/34 chunks dimension=1024 calls=%d failures=%d embedding_latency=%s",
		observed.calls, observed.failures, durationSummary(observed.latency))
}

func durationSummary(values []time.Duration) string {
	if len(values) == 0 {
		return "count=0"
	}
	ordered := append([]time.Duration(nil), values...)
	sort.Slice(ordered, func(left, right int) bool { return ordered[left] < ordered[right] })
	total := time.Duration(0)
	for _, value := range ordered {
		total += value
	}
	p95 := (95*len(ordered) + 99) / 100
	return fmt.Sprintf("count=%d avg=%s p95=%s", len(ordered), total/time.Duration(len(ordered)), ordered[p95-1])
}
