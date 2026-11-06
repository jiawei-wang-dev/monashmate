package retrieval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/baseline"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
)

func TestControlledBaselineMockRerankerIntegration(t *testing.T) {
	repositoryRoot := filepath.Clean(filepath.Join("..", "..", ".."))
	manifest, err := baseline.Load(filepath.Join(repositoryRoot,
		"docs/migration/baselines/campus-retrieval-bge-m3-gate-11a67-25c.json"))
	if err != nil {
		t.Fatal(err)
	}
	qaContent, err := os.ReadFile(filepath.Join(repositoryRoot, "testdata/eval/real_document_qa.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []controlledRerankCase
	if err := json.Unmarshal(qaContent, &cases); err != nil {
		t.Fatal(err)
	}
	if manifest.Dataset.DocumentCount != 7 || manifest.Dataset.ChunkCount != 25 || len(cases) != 10 {
		t.Fatalf("controlled baseline=%d documents/%d chunks/%d QA", manifest.Dataset.DocumentCount,
			manifest.Dataset.ChunkCount, len(cases))
	}

	candidates, facts := controlledBaselineCandidates(manifest)
	store := &candidateStoreFake{bm25: candidates, dense: candidates}
	provider := &controlledMockReranker{relevantByQuery: make(map[string]map[string]struct{}, len(cases))}
	for _, item := range cases {
		provider.relevantByQuery[item.Query] = stringSet(item.RelevantFiles)
	}

	for _, item := range cases {
		t.Run(item.ID, func(t *testing.T) {
			validated := make(map[string]fact.ValidatedChunk)
			for id, value := range facts {
				if value.Chunk.DepartmentID == item.DepartmentID {
					validated[id] = value
				}
			}
			service, err := NewService(store, &validatorFake{values: validated},
				&embedderFake{dimension: 3, vector: []float32{1, 0, 0}}, provider,
				Config{Mode: ModeHybrid, BM25TopK: 20, DenseTopK: 20, FusionTopK: 30,
					RerankTopK: 20, FinalTopN: 5, RRFK: 60, EmbeddingModel: "mock", EmbeddingDimension: 3})
			if err != nil {
				t.Fatal(err)
			}
			response, err := service.Retrieve(context.Background(), Request{Query: item.Query,
				AllowedDepartments: []fact.DepartmentID{item.DepartmentID},
				AsOf:               time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), Mode: ModeHybrid})
			if err != nil {
				t.Fatal(err)
			}
			if len(response.Results) != 5 || !containsString(item.RelevantFiles, response.Results[0].SourceFilename) {
				t.Fatalf("top results = %#v", response.Results)
			}
			for _, result := range response.Results {
				if result.DepartmentID != item.DepartmentID {
					t.Fatalf("department scope leaked: %#v", result)
				}
				if result.Metadata["baseline_marker"] != result.ChunkID || !result.FactValidation.Validated {
					t.Fatalf("metadata or validation provenance was lost: %#v", result)
				}
			}
		})
	}
	if provider.calls != len(cases) || provider.scopeLeaks != 0 {
		t.Fatalf("mock reranker calls=%d scope_leaks=%d", provider.calls, provider.scopeLeaks)
	}

	first := cases[0]
	validated := make(map[string]fact.ValidatedChunk)
	for id, value := range facts {
		if value.Chunk.DepartmentID == first.DepartmentID {
			validated[id] = value
		}
	}
	disabled, err := NewService(store, &validatorFake{values: validated},
		&embedderFake{dimension: 3, vector: []float32{1, 0, 0}}, nil,
		Config{Mode: ModeHybrid, BM25TopK: 20, DenseTopK: 20, FusionTopK: 30,
			RerankTopK: 20, FinalTopN: 5, RRFK: 60, EmbeddingModel: "mock", EmbeddingDimension: 3})
	if err != nil {
		t.Fatal(err)
	}
	response, err := disabled.Retrieve(context.Background(), Request{Query: first.Query,
		AllowedDepartments: []fact.DepartmentID{first.DepartmentID},
		AsOf:               time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), Mode: ModeHybrid})
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range response.Results {
		if result.RerankProvider != "" || result.RerankScore != nil {
			t.Fatalf("disabled reranker changed baseline result: %#v", result)
		}
	}
}

type controlledRerankCase struct {
	ID            string            `json:"id"`
	DepartmentID  fact.DepartmentID `json:"dept_id"`
	Query         string            `json:"query"`
	RelevantFiles []string          `json:"relevant_files"`
}

type controlledMockReranker struct {
	relevantByQuery map[string]map[string]struct{}
	calls           int
	scopeLeaks      int
}

func (r *controlledMockReranker) Rerank(_ context.Context, query string, candidates []rerank.Candidate,
	topK int) ([]rerank.Result, error) {
	r.calls++
	departments := make(map[any]struct{})
	for _, candidate := range candidates {
		departments[candidate.Metadata["department_id"]] = struct{}{}
	}
	if len(departments) > 1 {
		r.scopeLeaks++
	}
	ordered := append([]rerank.Candidate(nil), candidates...)
	relevant := r.relevantByQuery[query]
	sort.SliceStable(ordered, func(left, right int) bool {
		_, leftRelevant := relevant[metadataStringValue(ordered[left].Metadata, "source_filename")]
		_, rightRelevant := relevant[metadataStringValue(ordered[right].Metadata, "source_filename")]
		return leftRelevant && !rightRelevant
	})
	limit := min(topK, len(ordered))
	results := make([]rerank.Result, 0, limit)
	for index, candidate := range ordered[:limit] {
		results = append(results, rerank.Result{Candidate: candidate,
			Score: float64(limit - index), Provider: "controlled_mock"})
	}
	return results, nil
}

func controlledBaselineCandidates(manifest baseline.Manifest) ([]SearchCandidate, map[string]fact.ValidatedChunk) {
	candidates := make([]SearchCandidate, 0, manifest.Dataset.ChunkCount)
	validated := make(map[string]fact.ValidatedChunk, manifest.Dataset.ChunkCount)
	for _, document := range manifest.Dataset.Documents {
		department := fact.DepartmentHQAQ
		if strings.Contains(document.RelativePath, "中法学院") {
			department = fact.DepartmentZFXY
		}
		documentID := "doc_" + document.SHA256[:16]
		for _, chunk := range document.Chunks {
			metadata := map[string]any{"baseline_marker": chunk.ID, "source_filename": document.Filename,
				"department_id": string(department)}
			candidate := SearchCandidate{ChunkID: chunk.ID, DocumentID: documentID,
				VersionID: document.VersionID, DepartmentID: department, Title: document.Filename,
				Content: "controlled content " + chunk.ID, SectionPath: chunk.SectionPath, Score: 1,
				Metadata: metadata}
			candidates = append(candidates, candidate)
			validated[chunk.ID] = fact.ValidatedChunk{
				Chunk: fact.Chunk{ID: chunk.ID, DocumentID: documentID, VersionID: document.VersionID,
					DepartmentID: department, Title: document.Filename, Content: candidate.Content,
					SectionPath: chunk.SectionPath, ChunkIndex: chunk.Index, ContentHash: chunk.ContentHash,
					Metadata: metadata},
				Document: fact.Document{ID: documentID, DepartmentID: department, Title: document.Filename,
					DocumentType: "policy", SourceType: "controlled"},
				Version: fact.DocumentVersion{ID: document.VersionID, DocumentID: documentID,
					Status: fact.VersionActive, SourceFilename: document.Filename},
			}
		}
	}
	return candidates, validated
}

func stringSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func containsString(values []string, target string) bool {
	_, ok := stringSet(values)[target]
	return ok
}

func metadataStringValue(metadata map[string]any, key string) string {
	value, _ := metadata[key].(string)
	return value
}
