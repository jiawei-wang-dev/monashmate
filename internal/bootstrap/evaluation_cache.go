package bootstrap

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
)

type evaluationEmbeddings struct {
	mu       sync.Mutex
	provider embedding.Provider
	values   map[string][]float32
}

func (p *evaluationEmbeddings) Dimension() int { return p.provider.Dimension() }
func (p *evaluationEmbeddings) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([][]float32, 0, len(texts))
	for _, text := range texts {
		vector, ok := p.values[text]
		if !ok {
			vectors, err := p.provider.Embed(ctx, []string{text})
			if err != nil {
				return nil, err
			}
			if len(vectors) != 1 || len(vectors[0]) != p.Dimension() {
				return nil, retrieval.ErrUnavailable
			}
			vector = vectors[0]
			p.values[text] = append([]float32(nil), vector...)
		}
		out = append(out, append([]float32(nil), vector...))
	}
	return out, nil
}

type evaluationCandidates struct {
	mu     sync.Mutex
	source retrieval.CandidateStore
	values map[string][]retrieval.SearchCandidate
}

func (p *evaluationCandidates) SearchBM25(ctx context.Context, q string, d []fact.DepartmentID, k int) ([]retrieval.SearchCandidate, error) {
	return p.search(ctx, q, d, k, nil)
}
func (p *evaluationCandidates) SearchDense(ctx context.Context, v []float32, d []fact.DepartmentID, k int) ([]retrieval.SearchCandidate, error) {
	return p.search(ctx, "", d, k, v)
}
func (p *evaluationCandidates) search(ctx context.Context, q string, d []fact.DepartmentID, k int, v []float32) ([]retrieval.SearchCandidate, error) {
	key, _ := json.Marshal([]any{q, d, k, v})
	p.mu.Lock()
	defer p.mu.Unlock()
	if result, ok := p.values[string(key)]; ok {
		return append([]retrieval.SearchCandidate(nil), result...), nil
	}
	var result []retrieval.SearchCandidate
	var err error
	if v == nil {
		result, err = p.source.SearchBM25(ctx, q, d, k)
	} else {
		result, err = p.source.SearchDense(ctx, v, d, k)
	}
	if err != nil {
		return nil, err
	}
	p.values[string(key)] = append([]retrieval.SearchCandidate(nil), result...)
	return result, nil
}
