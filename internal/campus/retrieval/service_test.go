package retrieval

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
)

func TestHybridRetrievalReusesRRFAndDeduplicates(t *testing.T) {
	store := &candidateStoreFake{
		bm25:  []SearchCandidate{{ChunkID: "shared", Score: 9}, {ChunkID: "lexical", Score: 8}},
		dense: []SearchCandidate{{ChunkID: "shared", Score: .9}, {ChunkID: "semantic", Score: .8}},
	}
	validator := &validatorFake{values: validatedFacts("shared", "lexical", "semantic")}
	service := newTestService(t, store, validator, &embedderFake{}, nil, ModeHybrid)
	response, err := service.Retrieve(context.Background(), validRequest(ModeHybrid))
	if err != nil {
		t.Fatal(err)
	}
	if response.Stats.BM25Count != 2 || response.Stats.DenseCount != 2 || response.Stats.FusionCount != 3 {
		t.Fatalf("stats = %#v", response.Stats)
	}
	if len(response.Results) != 3 || response.Results[0].ChunkID != "shared" ||
		response.Results[0].BM25Rank == nil || response.Results[0].DenseRank == nil {
		t.Fatalf("results = %#v", response.Results)
	}
}

func TestValidationIsSingleBatchPreservesRankingAndHydratesFromMySQL(t *testing.T) {
	store := &candidateStoreFake{bm25: []SearchCandidate{
		{ChunkID: "stale_archived", Title: "stale ES", Score: 10},
		{ChunkID: "valid_1", Title: "untrusted ES title", Content: "untrusted", Score: 9},
		{ChunkID: "wrong_department", Score: 8},
		{ChunkID: "valid_2", Score: 7},
		{ChunkID: "future", Score: 6},
		{ChunkID: "expired", Score: 5},
		{ChunkID: "pending", Score: 4},
	}}
	facts := validatedFacts("valid_1", "valid_2")
	first := facts["valid_1"]
	first.Chunk.Title = "authoritative title"
	first.Chunk.Content = "authoritative content"
	facts["valid_1"] = first
	validator := &validatorFake{values: facts}
	service := newTestService(t, store, validator, nil, nil, ModeBM25)
	response, err := service.Retrieve(context.Background(), validRequest(ModeBM25))
	if err != nil {
		t.Fatal(err)
	}
	if validator.calls != 1 || len(validator.ids) != 7 {
		t.Fatalf("validation calls=%d ids=%v", validator.calls, validator.ids)
	}
	if got := []string{response.Results[0].ChunkID, response.Results[1].ChunkID}; !reflect.DeepEqual(got, []string{"valid_1", "valid_2"}) {
		t.Fatalf("validated order = %v", got)
	}
	if response.Results[0].Title != "authoritative title" || response.Results[0].Content != "authoritative content" {
		t.Fatalf("result was not hydrated from MySQL: %#v", response.Results[0])
	}
	if validator.scope.AllowedDepartments[0] != fact.DepartmentJWC || validator.scope.AsOf.IsZero() {
		t.Fatalf("validation scope = %#v", validator.scope)
	}
}

func TestRerankerFallbackMetadataAndOrder(t *testing.T) {
	store := &candidateStoreFake{bm25: []SearchCandidate{
		{ChunkID: "one", Title: "other", Score: 2},
		{ChunkID: "two", Title: "deadline policy", Score: 1},
	}}
	composite, err := rerank.NewComposite(failingReranker{}, rerank.NewRuleBased())
	if err != nil {
		t.Fatal(err)
	}
	facts := validatedFacts("one", "two")
	two := facts["two"]
	two.Chunk.Title = "deadline policy"
	facts["two"] = two
	service := newTestService(t, store, &validatorFake{values: facts}, nil, composite, ModeBM25)
	request := validRequest(ModeBM25)
	request.Query = "deadline policy"
	response, err := service.Retrieve(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].ChunkID != "two" || response.Results[0].RerankFallback != "external_unavailable" {
		t.Fatalf("results = %#v", response.Results)
	}
}

func TestRerankerSuccessControlsCandidateOrder(t *testing.T) {
	store := &candidateStoreFake{bm25: []SearchCandidate{{ChunkID: "one", Score: 2}, {ChunkID: "two", Score: 1}}}
	service := newTestService(t, store, &validatorFake{values: validatedFacts("one", "two")}, nil, reverseReranker{}, ModeBM25)
	response, err := service.Retrieve(context.Background(), validRequest(ModeBM25))
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].ChunkID != "two" || response.Results[0].RerankProvider != "test" || response.Results[0].RerankScore == nil {
		t.Fatalf("results = %#v", response.Results)
	}
}

func TestRerankerOnlyReceivesMySQLValidatedAuthoritativeCandidates(t *testing.T) {
	store := &candidateStoreFake{bm25: []SearchCandidate{
		{ChunkID: "authorized", DepartmentID: fact.DepartmentJWC, Title: "stale ES title", Content: "stale ES content", Score: 2},
		{ChunkID: "archived", DepartmentID: fact.DepartmentJWC, Content: "must not leave process", Score: 1},
		{ChunkID: "wrong_department", DepartmentID: fact.DepartmentHQAQ, Content: "must not leave process", Score: .5},
	}}
	facts := validatedFacts("authorized")
	authorized := facts["authorized"]
	authorized.Chunk.Title = "authoritative title"
	authorized.Chunk.Content = "authoritative content"
	facts["authorized"] = authorized
	capture := &capturingReranker{}
	service := newTestService(t, store, &validatorFake{values: facts}, nil, capture, ModeBM25)
	response, err := service.Retrieve(context.Background(), validRequest(ModeBM25))
	if err != nil {
		t.Fatal(err)
	}
	if len(capture.candidates) != 1 || capture.candidates[0].ChunkID != "authorized" ||
		capture.candidates[0].Title != "authoritative title" || capture.candidates[0].Content != "authoritative content" {
		t.Fatalf("reranker candidates = %#v", capture.candidates)
	}
	if len(response.Results) != 1 || response.Results[0].ChunkID != "authorized" {
		t.Fatalf("results = %#v", response.Results)
	}
	if response.Stats.PreValidationCount != 3 || response.Stats.RerankCount != 1 {
		t.Fatalf("stats = %#v", response.Stats)
	}
}

func TestRetrievalRejectsEmptyScopeAndDenseDimensionMismatch(t *testing.T) {
	_, err := NewService(&candidateStoreFake{}, &validatorFake{}, &embedderFake{dimension: 2}, nil,
		Config{Mode: ModeDense, BM25TopK: 1, DenseTopK: 1, FusionTopK: 1, RerankTopK: 1,
			FinalTopN: 1, RRFK: 60, EmbeddingDimension: 3})
	if err == nil {
		t.Fatal("NewService() dimension mismatch error = nil")
	}
	service := newTestService(t, &candidateStoreFake{}, &validatorFake{}, nil, nil, ModeBM25)
	request := validRequest(ModeBM25)
	request.AllowedDepartments = nil
	if _, err := service.Retrieve(context.Background(), request); err == nil {
		t.Fatal("Retrieve() empty scope error = nil")
	}
}

func newTestService(t *testing.T, store CandidateStore, validator FactValidator, embedder *embedderFake, ranker rerank.Reranker, mode Mode) *Service {
	t.Helper()
	var provider embedding.Provider
	if embedder != nil {
		if embedder.dimension == 0 {
			embedder.dimension = 3
		}
		if embedder.vector == nil {
			embedder.vector = []float32{1, 0, 0}
		}
		provider = embedder
	}
	service, err := NewService(store, validator, provider, ranker, Config{Mode: mode, BM25TopK: 20,
		DenseTopK: 20, FusionTopK: 20, RerankTopK: 20, FinalTopN: 10, RRFK: 60,
		EmbeddingModel: "embed-v1", EmbeddingDimension: 3})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func validRequest(mode Mode) Request {
	return Request{Query: "deadline", AllowedDepartments: []fact.DepartmentID{fact.DepartmentJWC},
		AsOf: time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC), Mode: mode}
}

func validatedFacts(ids ...string) map[string]fact.ValidatedChunk {
	result := make(map[string]fact.ValidatedChunk, len(ids))
	for _, id := range ids {
		result[id] = fact.ValidatedChunk{
			Chunk: fact.Chunk{ID: id, DocumentID: "doc_" + id, VersionID: "ver_" + id,
				DepartmentID: fact.DepartmentJWC, Title: "title " + id, Content: "content " + id,
				ContentHash: "hash_" + id, Metadata: map[string]any{"source": "mysql"}},
			Document: fact.Document{ID: "doc_" + id, DepartmentID: fact.DepartmentJWC},
			Version:  fact.DocumentVersion{ID: "ver_" + id, Status: fact.VersionActive},
		}
	}
	return result
}

type candidateStoreFake struct {
	bm25, dense []SearchCandidate
}

func (f *candidateStoreFake) SearchBM25(context.Context, string, []fact.DepartmentID, int) ([]SearchCandidate, error) {
	return append([]SearchCandidate(nil), f.bm25...), nil
}
func (f *candidateStoreFake) SearchDense(context.Context, []float32, []fact.DepartmentID, int) ([]SearchCandidate, error) {
	return append([]SearchCandidate(nil), f.dense...), nil
}

type validatorFake struct {
	values map[string]fact.ValidatedChunk
	calls  int
	ids    []string
	scope  fact.ValidationScope
}

func (f *validatorFake) ValidateChunks(_ context.Context, ids []string, scope fact.ValidationScope) (map[string]fact.ValidatedChunk, error) {
	f.calls++
	f.ids = append([]string(nil), ids...)
	f.scope = scope
	return f.values, nil
}

type embedderFake struct {
	dimension int
	vector    []float32
}

func (f *embedderFake) Embed(context.Context, []string) ([][]float32, error) {
	return [][]float32{append([]float32(nil), f.vector...)}, nil
}
func (f *embedderFake) Dimension() int { return f.dimension }

type failingReranker struct{}

func (failingReranker) Rerank(context.Context, string, []rerank.Candidate, int) ([]rerank.Result, error) {
	return nil, errors.New("external down")
}

type reverseReranker struct{}

func (reverseReranker) Rerank(_ context.Context, _ string, candidates []rerank.Candidate, topK int) ([]rerank.Result, error) {
	results := make([]rerank.Result, 0, min(topK, len(candidates)))
	for index := len(candidates) - 1; index >= 0 && len(results) < topK; index-- {
		results = append(results, rerank.Result{Candidate: candidates[index], Score: float64(len(candidates) - index), Provider: "test"})
	}
	return results, nil
}

type capturingReranker struct {
	candidates []rerank.Candidate
}

func (r *capturingReranker) Rerank(_ context.Context, _ string, candidates []rerank.Candidate, _ int) ([]rerank.Result, error) {
	r.candidates = append([]rerank.Candidate(nil), candidates...)
	results := make([]rerank.Result, 0, len(candidates))
	for index, candidate := range candidates {
		results = append(results, rerank.Result{Candidate: candidate, Score: float64(len(candidates) - index), Provider: "capture"})
	}
	return results, nil
}

func TestCitationTitleUsesAuthoritativeDocumentRatherThanSectionHeading(t *testing.T) {
	values := validatedFacts("one")
	v := values["one"]
	v.Document.Title = "Academic Transcripts"
	v.Chunk.Title = "Academic transcripts"
	values["one"] = v
	service := newTestService(t, &candidateStoreFake{bm25: []SearchCandidate{{ChunkID: "one", Score: 1}}}, &validatorFake{values: values}, nil, nil, ModeBM25)
	out, err := service.Retrieve(context.Background(), validRequest(ModeBM25))
	if err != nil {
		t.Fatal(err)
	}
	if out.Results[0].Title != "Academic Transcripts" || out.Results[0].DocumentID != v.Document.ID {
		t.Fatal("citation substituted a section label for document identity")
	}
}

func TestRRFOrderFallbackIsNotARelevanceProbability(t *testing.T) {
	dense := .9
	fallback, err := rerankCandidates(context.Background(), rerank.NewPreserveOrder(), "policy", []RankedCandidate{{SearchCandidate: SearchCandidate{ChunkID: "one"}, RRFScore: .03, DenseScore: &dense}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(fallback) != 1 || fallback[0].RerankScore != nil || fallback[0].DenseScore == nil || *fallback[0].DenseScore != dense || fallback[0].RRFScore != .03 {
		t.Fatalf("fusion rank was presented as model probability: %+v", fallback)
	}
}
