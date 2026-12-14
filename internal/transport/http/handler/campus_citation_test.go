package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	campuscontext "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/context"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

// Only the external search, embedding and fact stores are fixtures. Both
// search legs rank the retired version first, without usable section paths.
type citationFixture struct{ batches atomic.Int32 }

func (*citationFixture) Dimension() int { return 1 }
func (*citationFixture) Embed(context.Context, []string) ([][]float32, error) {
	return [][]float32{{1}}, nil
}
func (*citationFixture) SearchBM25(context.Context, string, []fact.DepartmentID, int) ([]retrieval.SearchCandidate, error) {
	return []retrieval.SearchCandidate{{ChunkID: "old", Score: 9}, {ChunkID: "current", Score: 6}}, nil
}
func (*citationFixture) SearchDense(context.Context, []float32, []fact.DepartmentID, int) ([]retrieval.SearchCandidate, error) {
	return []retrieval.SearchCandidate{{ChunkID: "old", Score: .99}, {ChunkID: "current", Score: .92}}, nil
}

const sampleExcerpt = "For the 2026 course workshop, enrol at least three days before the session."

func (f *citationFixture) ValidateChunks(_ context.Context, ids []string, scope fact.ValidationScope) (map[string]fact.ValidatedChunk, error) {
	f.batches.Add(1)
	if strings.Join(ids, ",") != "old,current" || len(scope.AllowedDepartments) != 1 || scope.AllowedDepartments[0] != fact.DepartmentJWC || scope.AsOf.Year() != 2026 {
		return nil, fmt.Errorf("unexpected validation scope or candidates")
	}
	return map[string]fact.ValidatedChunk{"current": {
		Chunk: fact.Chunk{ID: "current", DocumentID: "workshop", VersionID: "v2", DepartmentID: fact.DepartmentJWC, ChunkIndex: 7,
			Content: sampleExcerpt, ContentHash: fmt.Sprintf("%x", sha256.Sum256([]byte(sampleExcerpt)))},
		Document: fact.Document{ID: "workshop", DepartmentID: fact.DepartmentJWC, Title: "Course workshops 2026 · Sample guide", DocumentType: "policy"},
		Version:  fact.DocumentVersion{ID: "v2", DocumentID: "workshop", Status: fact.VersionActive},
	}}, nil
}

func TestCampusChatVerifiedCitationRoundTrip(t *testing.T) {
	f := &citationFixture{}
	retriever, err := retrieval.NewService(f, f, f, nil, retrieval.Config{Mode: retrieval.ModeHybrid, BM25TopK: 20, DenseTopK: 20, FusionTopK: 30, RerankTopK: 20, FinalTopN: 5, RRFK: 60, EmbeddingDimension: 1})
	if err != nil {
		t.Fatal(err)
	}
	processor, err := evidence.NewProcessor(f, evidence.ScoringPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	assembler, err := campuscontext.NewAssembler(campuscontext.Config{MaxCharacters: 16000, SingleItemMaxRunes: 4000})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := department.DefaultConfigRegistry()
	if err != nil {
		t.Fatal(err)
	}
	runner, err := department.NewRunner(registry, nil, retriever, processor, assembler, nil)
	if err != nil {
		t.Fatal(err)
	}
	fanout, err := department.NewFanout(runner, department.FanoutConfig{MaxConcurrentDepartments: 1, GlobalTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	models := graph.DeterministicModels{}
	runtime, err := graph.NewRuntime(context.Background(), models, models, models, nil, nil, nil, fanout, assembler, registry, nil, graph.Config{Timeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	chat := NewCampusChat(runtime, nil)
	chat.now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	router := campusChatRouter(chat, auth.Principal{UserID: "demo", Role: auth.RoleStudent, DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC})})
	const payload = `{"query":"When should I enrol for the 2026 course workshop?","session_id":"workshop-demo","dept_ids":null}`
	response := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/campus-chat", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, req)
	var body struct {
		Data compat.CampusChatResult `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	got := body.Data
	if response.Code != http.StatusOK || !got.Verification.Passed || len(got.Citations) != 1 || f.batches.Load() != 1 ||
		got.Answer != sampleExcerpt+" [E1]" || got.Citations[0].ChunkIndex != 7 || got.Citations[0].Snippet != sampleExcerpt ||
		got.Citations[0].DocumentID != "workshop" || strings.Contains(response.Body.String(), "evidence_id") {
		t.Fatalf("status=%d batches=%d response=%s", response.Code, f.batches.Load(), response.Body)
	}
	t.Logf("synthetic chat response: %s", response.Body)
}
