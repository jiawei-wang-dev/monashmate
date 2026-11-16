package bootstrap

import (
	"context"
	"errors"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

type countedEvaluationEmbedding struct {
	calls int
	fail  bool
}

func (p *countedEvaluationEmbedding) Dimension() int { return 2 }
func (p *countedEvaluationEmbedding) Embed(context.Context, []string) ([][]float32, error) {
	p.calls++
	if p.fail {
		return nil, errors.New("provider unavailable")
	}
	return [][]float32{{1, 2}}, nil
}
func TestEvaluationVectorCacheReusesSuccessfulValuesWithoutSharingMutableSlices(t *testing.T) {
	provider := &countedEvaluationEmbedding{}
	cache := &evaluationEmbeddings{provider: provider, values: map[string][]float32{}}
	first, err := cache.Embed(context.Background(), []string{"same query"})
	if err != nil {
		t.Fatal(err)
	}
	first[0][0] = 999
	second, err := cache.Embed(context.Background(), []string{"same query"})
	if err != nil {
		t.Fatal(err)
	}
	if provider.calls != 1 || second[0][0] != 1 {
		t.Fatalf("calls=%d vector=%v", provider.calls, second)
	}
	provider.fail = true
	if _, err := cache.Embed(context.Background(), []string{"new query"}); err == nil {
		t.Fatal("failed provider cached as successful vector")
	}
	if _, ok := cache.values["new query"]; ok {
		t.Fatal("failure poisoned cache")
	}
}

type scopedEvaluationCandidates struct{ calls int }

func (p *scopedEvaluationCandidates) SearchBM25(_ context.Context, _ string, d []fact.DepartmentID, _ int) ([]retrieval.SearchCandidate, error) {
	p.calls++
	return []retrieval.SearchCandidate{{ChunkID: string(d[0])}}, nil
}
func (p *scopedEvaluationCandidates) SearchDense(ctx context.Context, _ []float32, d []fact.DepartmentID, k int) ([]retrieval.SearchCandidate, error) {
	return p.SearchBM25(ctx, "", d, k)
}
func TestEvaluationCandidateCacheKeepsDepartmentAndSearchModeSeparate(t *testing.T) {
	source := &scopedEvaluationCandidates{}
	cache := &evaluationCandidates{source: source, values: map[string][]retrieval.SearchCandidate{}}
	ctx := context.Background()
	d := []fact.DepartmentID{"student-services"}
	first, _ := cache.SearchBM25(ctx, "query", d, 20)
	first[0].ChunkID = "changed"
	second, _ := cache.SearchBM25(ctx, "query", d, 20)
	if second[0].ChunkID != "student-services" || source.calls != 1 {
		t.Fatal("comparison lost candidate identity")
	}
	other, _ := cache.SearchBM25(ctx, "query", []fact.DepartmentID{"campus-safety"}, 20)
	if other[0].ChunkID != "campus-safety" {
		t.Fatal("scope leaked between comparisons")
	}
	_, _ = cache.SearchDense(ctx, []float32{1, 2}, d, 20)
	if source.calls != 3 {
		t.Fatalf("independent query keys collapsed: %d", source.calls)
	}
}
