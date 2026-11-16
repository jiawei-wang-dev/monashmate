package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

type campusCandidateFixture struct{}

func (campusCandidateFixture) SearchBM25(context.Context, string, []fact.DepartmentID, int) ([]retrieval.SearchCandidate, error) {
	return []retrieval.SearchCandidate{{ChunkID: "one", Score: 3}, {ChunkID: "wrong-scope", Score: 2}, {ChunkID: "two", Score: 1}}, nil
}
func (campusCandidateFixture) SearchDense(context.Context, []float32, []fact.DepartmentID, int) ([]retrieval.SearchCandidate, error) {
	return nil, nil
}

type campusFactFixture struct{}

func (campusFactFixture) ValidateChunks(_ context.Context, _ []string, scope fact.ValidationScope) (map[string]fact.ValidatedChunk, error) {
	result := map[string]fact.ValidatedChunk{}
	for _, id := range []string{"one", "two"} {
		if len(scope.AllowedDepartments) != 1 || scope.AllowedDepartments[0] != fact.DepartmentJWC {
			continue
		}
		result[id] = fact.ValidatedChunk{Chunk: fact.Chunk{ID: id, DocumentID: "doc_" + id, VersionID: "ver_" + id, DepartmentID: fact.DepartmentJWC, Title: "authoritative " + id, Content: "policy " + id, ContentHash: "hash_" + id, Metadata: map[string]any{"source": "mysql"}}, Document: fact.Document{ID: "doc_" + id, DepartmentID: fact.DepartmentJWC}, Version: fact.DocumentVersion{ID: "ver_" + id, Status: fact.VersionActive}}
	}
	return result, nil
}
func TestCampusCompositionRerankerSwitchAndFailurePreserveRRF(t *testing.T) {
	for _, mode := range []string{"disabled", "rule", "external", "unavailable", "invalid", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/v1/rerank" {
					t.Error("incorrect rerank endpoint")
				}
				var request struct {
					Documents []string `json:"documents"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if !reflect.DeepEqual(request.Documents, []string{"authoritative one\npolicy one", "authoritative two\npolicy two"}) {
					t.Errorf("unvalidated or incomplete candidates: %v", request.Documents)
				}
				switch mode {
				case "unavailable":
					w.WriteHeader(500)
				case "invalid":
					w.Write([]byte(`{"results":[{"index":7,"relevance_score":1}]}`))
				case "timeout":
					select {
					case <-r.Context().Done():
					case <-time.After(200 * time.Millisecond):
					}
				default:
					w.Write([]byte(`{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.2}]}`))
				}
			}))
			defer server.Close()
			cfg := config.Default()
			cfg.CampusRetrieval.Mode = "bm25"
			cfg.Rerank.Enabled = mode != "disabled"
			cfg.Rerank.Provider = "external"
			if mode == "rule" {
				cfg.Rerank.Provider = "rule"
			}
			cfg.Rerank.BaseURL = server.URL + "/v1"
			cfg.Rerank.Model = "local-test"
			cfg.Rerank.APIKeyEnv = "CAMPUS_RERANK_TEST_KEY"
			cfg.Rerank.Timeout = config.Duration(time.Second)
			if mode == "timeout" {
				cfg.Rerank.Timeout = config.Duration(20 * time.Millisecond)
			}
			t.Setenv(cfg.Rerank.APIKeyEnv, "local-fixture-key")
			service, err := buildCampusRetriever(cfg, campusCandidateFixture{}, campusFactFixture{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			out, err := service.Retrieve(context.Background(), retrieval.Request{Query: "policy", AllowedDepartments: []fact.DepartmentID{fact.DepartmentJWC}, AsOf: time.Now().UTC()})
			if err != nil {
				t.Fatal(err)
			}
			expected := []string{"one", "two"}
			if mode == "external" {
				expected = []string{"two", "one"}
			}
			if len(out.Results) != 2 || !reflect.DeepEqual([]string{out.Results[0].ChunkID, out.Results[1].ChunkID}, expected) {
				t.Fatalf("unexpected order: %+v", out.Results)
			}
			if out.Stats.RerankApplied != (mode == "external") {
				t.Fatalf("incorrect applied flag: %+v", out.Stats)
			}
			if mode == "disabled" || mode == "rule" {
				if calls.Load() != 0 {
					t.Fatal("disabled external provider was called")
				}
			} else if calls.Load() != 1 {
				t.Fatal("expected exactly one provider request")
			}
			if mode == "unavailable" || mode == "invalid" || mode == "timeout" {
				if out.Stats.RerankProvider != "rrf" || out.Stats.RerankFallback == "" {
					t.Fatalf("fallback not observable: %+v", out.Stats)
				}
			}
			for _, value := range out.Results {
				if value.DepartmentID != fact.DepartmentJWC || !value.FactValidation.Validated || value.ContentHash == "" || value.Metadata["source"] != "mysql" {
					t.Fatal("fact or evidence metadata lost")
				}
			}
		})
	}
}

func TestCampusExternalRerankerMissingKeyFailsBeforeRequests(t *testing.T) {
	cfg := config.Default()
	cfg.CampusRetrieval.Mode = "bm25"
	cfg.Rerank.Enabled = true
	cfg.Rerank.Provider = "external"
	cfg.Rerank.BaseURL = "https://provider.invalid/v1"
	cfg.Rerank.Model = "model"
	cfg.Rerank.APIKeyEnv = "CAMPUS_MISSING_KEY"
	t.Setenv(cfg.Rerank.APIKeyEnv, "")
	if _, err := buildCampusRetriever(cfg, campusCandidateFixture{}, campusFactFixture{}, nil); err == nil {
		t.Fatal("missing external credentials accepted")
	}
}
