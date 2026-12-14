package retrieval

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type slowEmbedding struct{}

func (slowEmbedding) Dimension() int { return 3 }
func (slowEmbedding) Embed(ctx context.Context, _ []string) ([][]float32, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestEmbeddingPreservesParentDeadline(t *testing.T) {
	validator := &validatorFake{}
	service := newTestService(t, &candidateStoreFake{}, validator, &embedderFake{}, nil, ModeHybrid)
	service.embedder = slowEmbedding{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	response, err := service.Retrieve(ctx, validRequest(ModeHybrid))
	if !errors.Is(err, context.DeadlineExceeded) || validator.calls != 0 || len(response.Results) != 0 {
		t.Fatalf("deadline lost: err=%v validation calls=%d", err, validator.calls)
	}
}

type cancelAfterValidation struct{ cancel context.CancelFunc }

func (v cancelAfterValidation) ValidateChunks(_ context.Context, _ []string, _ fact.ValidationScope) (map[string]fact.ValidatedChunk, error) {
	v.cancel()
	return validatedFacts("one"), nil
}

func TestCanceledRequestStopsBeforeReranking(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ranker := &capturingReranker{}
	service := newTestService(t, &candidateStoreFake{bm25: []SearchCandidate{{ChunkID: "one"}}}, cancelAfterValidation{cancel}, nil, ranker, ModeBM25)
	response, err := service.Retrieve(ctx, validRequest(ModeBM25))
	if !errors.Is(err, context.Canceled) || len(response.Results) != 0 || len(ranker.candidates) != 0 {
		t.Fatalf("canceled request: err=%v results=%d sent=%d", err, len(response.Results), len(ranker.candidates))
	}
}
