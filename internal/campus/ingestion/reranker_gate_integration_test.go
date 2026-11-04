package ingestion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/baseline"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/chunker"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	campusretrieval "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	campusevaluation "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval/evaluation"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
)

const rerankerGateIndex = "campus-bge-m3-gate-11a7-test"

var rerankerGateCaseIDs = []string{
	"zf-luggage-valuables",
	"zf-defense-location",
	"zf-literature-count",
	"hq-gate-control",
	"hq-typhoon-outdoor",
}

func TestRealSiliconFlowRerankerGate(t *testing.T) {
	if os.Getenv("WATCHOPS_RERANK_REAL_GATE") != "1" {
		t.Skip("real reranker gate requires WATCHOPS_RERANK_REAL_GATE=1")
	}
	apiKey := strings.TrimSpace(os.Getenv("SILICONFLOW_API_KEY"))
	assetRoot := strings.TrimSpace(os.Getenv("WATCHOPS_CAMPUS_ASSET_ROOT"))
	python := strings.TrimSpace(os.Getenv("WATCHOPS_CAMPUS_PARSER_PYTHON"))
	esAddress := strings.TrimSpace(os.Getenv("WATCHOPS_CAMPUS_ES_TEST_URL"))
	if apiKey == "" || assetRoot == "" || python == "" || esAddress == "" {
		t.Fatal("real reranker gate requires API key, controlled asset root, parser Python, and test Elasticsearch")
	}
	if esAddress != "http://127.0.0.1:9200" && esAddress != "http://localhost:9200" {
		t.Fatalf("Elasticsearch endpoint %q is not the approved isolated local test endpoint", esAddress)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	repositoryRoot := ingestionRepositoryRoot(t)
	manifest, err := baseline.Load(filepath.Join(repositoryRoot,
		"docs/migration/baselines/campus-retrieval-bge-m3-gate-11a67-25c.json"))
	if err != nil {
		t.Fatal(err)
	}
	chunks, validated := buildRerankerGateCorpus(t, ctx, repositoryRoot, assetRoot, python, manifest)
	if len(chunks) != 25 || len(validated) != 25 {
		t.Fatalf("controlled corpus=%d indexed/%d validated, want 25/25", len(chunks), len(validated))
	}

	esClient, err := elasticsearchplatform.New(elasticsearchplatform.Config{
		Addresses: []string{esAddress}, RequestTimeout: 15 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = esClient.Close(context.Background()) })
	assertIndexAbsent(t, ctx, esClient, rerankerGateIndex)
	indexStore, err := publishing.NewElasticsearchStoreWithVector(esClient, rerankerGateIndex, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if err := indexStore.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		response, deleteErr := esClient.Do(context.Background(), elasticsearchplatform.Request{
			Method: http.MethodDelete, Path: "/" + rerankerGateIndex,
		})
		if deleteErr != nil {
			t.Errorf("delete temporary index: %v", deleteErr)
			return
		}
		response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			t.Errorf("delete temporary index status=%d", response.StatusCode)
		}
	})

	embedder, err := embedding.NewOpenAICompatible(embedding.OpenAICompatibleConfig{
		BaseURL: "https://api.siliconflow.cn/v1", APIKey: apiKey,
		Model: "BAAI/bge-m3", Dimension: 1024, Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	embeddingCalls := 0
	documentInputs := make([]string, 0, len(chunks))
	for _, item := range chunks {
		documentInputs = append(documentInputs, publishing.EmbeddingInput(item))
	}
	documentEmbeddingStarted := time.Now()
	documentVectors, err := embedder.Embed(ctx, documentInputs)
	documentEmbeddingLatency := time.Since(documentEmbeddingStarted)
	embeddingCalls++
	if err != nil {
		t.Fatalf("document embedding request failed: %v", err)
	}
	if len(documentVectors) != len(chunks) {
		t.Fatalf("document vectors=%d want=%d", len(documentVectors), len(chunks))
	}
	for index, vector := range documentVectors {
		if len(vector) != 1024 {
			t.Fatalf("document vector %d dimension=%d", index, len(vector))
		}
		chunks[index].Embedding = vector
		chunks[index].EmbeddingModel = "BAAI/bge-m3"
		chunks[index].EmbeddingDimension = 1024
		chunks[index].EmbeddingInputVersion = publishing.EmbeddingInputVersionV1
	}
	indexingStarted := time.Now()
	if err := indexStore.BulkUpsert(ctx, chunks, 100); err != nil {
		t.Fatal(err)
	}
	indexingLatency := time.Since(indexingStarted)
	if count, err := indexStore.CountAll(ctx); err != nil || count != 25 {
		t.Fatalf("temporary index count=%d err=%v", count, err)
	}

	cases := loadRerankerGateCases(t, repositoryRoot)
	queries := make([]string, len(cases))
	for index, item := range cases {
		queries[index] = item.Query
	}
	queryEmbeddingStarted := time.Now()
	queryVectors, err := embedder.Embed(ctx, queries)
	queryEmbeddingLatency := time.Since(queryEmbeddingStarted)
	embeddingCalls++
	if err != nil {
		t.Fatalf("query embedding request failed: %v", err)
	}
	if len(queryVectors) != len(cases) {
		t.Fatalf("query vectors=%d want=%d", len(queryVectors), len(cases))
	}
	queryEmbedder := &rerankerGateQueryEmbedder{vectors: make(map[string][]float32, len(cases))}
	for index, item := range cases {
		if len(queryVectors[index]) != 1024 {
			t.Fatalf("query vector %s dimension=%d", item.ID, len(queryVectors[index]))
		}
		queryEmbedder.vectors[item.Query] = queryVectors[index]
	}

	candidateStore, err := campusretrieval.NewElasticsearchStore(esClient, rerankerGateIndex, "BAAI/bge-m3", 1024)
	if err != nil {
		t.Fatal(err)
	}
	validator := &rerankerGateValidator{values: validated}
	modes := []struct {
		name string
		mode campusretrieval.Mode
	}{
		{name: "bm25", mode: campusretrieval.ModeBM25},
		{name: "dense", mode: campusretrieval.ModeDense},
		{name: "hybrid", mode: campusretrieval.ModeHybrid},
	}
	results := make(map[string]map[string][]campusretrieval.Result, 4)
	latencies := make(map[string][]time.Duration, 4)
	failures := make(map[string]int, 4)
	for _, experiment := range modes {
		results[experiment.name] = make(map[string][]campusretrieval.Result, len(cases))
		service := newRerankerGateService(t, candidateStore, validator, queryEmbedder, nil, experiment.mode, 20)
		for _, item := range cases {
			started := time.Now()
			response, retrieveErr := service.Retrieve(ctx, campusretrieval.Request{Query: item.Query,
				AllowedDepartments: []fact.DepartmentID{item.DepartmentID}, AsOf: time.Now().UTC(), Mode: experiment.mode})
			latencies[experiment.name] = append(latencies[experiment.name], time.Since(started))
			if retrieveErr != nil {
				failures[experiment.name]++
				t.Fatalf("%s case %s: %v", experiment.name, item.ID, retrieveErr)
			}
			results[experiment.name][item.ID] = response.Results
		}
	}

	external, err := rerank.NewExternal(rerank.ExternalConfig{BaseURL: "https://api.siliconflow.cn/v1",
		APIKey: apiKey, Model: "BAAI/bge-reranker-v2-m3", Timeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	composite, err := rerank.NewComposite(external, rerank.NewRuleBased())
	if err != nil {
		t.Fatal(err)
	}
	results["reranked_hybrid"] = make(map[string][]campusretrieval.Result, len(cases))
	for index, item := range cases {
		rerankTopK := 20
		if index == 0 {
			rerankTopK = 5
		}
		service := newRerankerGateService(t, candidateStore, validator, queryEmbedder, composite,
			campusretrieval.ModeHybrid, rerankTopK)
		started := time.Now()
		response, retrieveErr := service.Retrieve(ctx, campusretrieval.Request{Query: item.Query,
			AllowedDepartments: []fact.DepartmentID{item.DepartmentID}, AsOf: time.Now().UTC(), Mode: campusretrieval.ModeHybrid})
		latencies["reranked_hybrid"] = append(latencies["reranked_hybrid"], time.Since(started))
		if retrieveErr != nil {
			failures["reranked_hybrid"]++
			t.Fatalf("reranked_hybrid case %s: %v", item.ID, retrieveErr)
		}
		results["reranked_hybrid"][item.ID] = response.Results
		stats := external.Snapshot()
		if stats.Calls != index+1 || stats.Failures != 0 {
			t.Fatalf("reranker request %d stats=%#v", index+1, stats)
		}
	}

	output := rerankerGateOutput{Model: "BAAI/bge-reranker-v2-m3", Endpoint: "https://api.siliconflow.cn/v1/rerank",
		DocumentCount: len(manifest.Dataset.Documents), ChunkCount: len(chunks), EmbeddingCalls: embeddingCalls,
		DocumentEmbeddingLatency: documentEmbeddingLatency, QueryEmbeddingLatency: queryEmbeddingLatency,
		IndexingLatency: indexingLatency, Metrics: make(map[string]campusevaluation.Metrics, len(results)),
		Latency: make(map[string]string, len(results)), Failures: failures, Results: make(map[string][]rerankerGateCaseOutput, len(results))}
	for name, values := range results {
		output.Metrics[name] = campusevaluation.Calculate(cases, values)
		output.Latency[name] = durationSummary(latencies[name])
		for _, item := range cases {
			output.Results[name] = append(output.Results[name], rerankerGateCaseOutput{ID: item.ID,
				Department: item.DepartmentID, Top5: gateResultIDs(values[item.ID]),
				RelevantRank: relevantRank(item, values[item.ID])})
			for _, result := range values[item.ID] {
				if result.DepartmentID != item.DepartmentID {
					output.ScopeLeakage++
				}
			}
		}
	}
	output.Reranker = external.Snapshot()
	if output.Reranker.Calls != 5 || output.Reranker.Successes != 5 || output.Reranker.Failures != 0 ||
		embeddingCalls != 2 || output.ScopeLeakage != 0 || validator.rejected != 0 {
		t.Fatalf("gate counters are invalid: %#v", output)
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("GATE11A7_RESULT=%s", encoded)
}

func buildRerankerGateCorpus(t *testing.T, ctx context.Context, repositoryRoot, assetRoot, python string,
	manifest baseline.Manifest) ([]publishing.IndexChunk, map[string]fact.ValidatedChunk) {
	t.Helper()
	worker, err := parser.NewPythonWorker(python, filepath.Join(repositoryRoot, "workers/parser-python/worker.py"))
	if err != nil {
		t.Fatal(err)
	}
	router, err := parser.NewRouter(parser.NewGoParser(), worker)
	if err != nil {
		t.Fatal(err)
	}
	documentChunker, err := chunker.New(chunker.Config{MinSize: manifest.Chunker.MinimumSize,
		TargetSize: manifest.Chunker.TargetSize, MaxSize: manifest.Chunker.MaximumSize})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	indexed := make([]publishing.IndexChunk, 0, manifest.Dataset.ChunkCount)
	validated := make(map[string]fact.ValidatedChunk, manifest.Dataset.ChunkCount)
	for _, expected := range manifest.Dataset.Documents {
		content, err := os.ReadFile(filepath.Join(assetRoot, filepath.FromSlash(expected.RelativePath)))
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(content)
		if hex.EncodeToString(digest[:]) != expected.SHA256 {
			t.Fatalf("source SHA-256 mismatch: %s", expected.Filename)
		}
		parsed, err := router.Parse(ctx, parser.ParseInput{Filename: expected.Filename, Content: content})
		if err != nil {
			t.Fatal(err)
		}
		parsed, err = parser.Normalize(parsed)
		if err != nil {
			t.Fatal(err)
		}
		drafts, err := documentChunker.Chunk(parsed)
		if err != nil {
			t.Fatal(err)
		}
		if len(drafts) != len(expected.Chunks) {
			t.Fatalf("%s chunks=%d want=%d", expected.Filename, len(drafts), len(expected.Chunks))
		}
		department := fact.DepartmentZFXY
		if strings.Contains(expected.RelativePath, "后勤与安全保卫部") {
			department = fact.DepartmentHQAQ
		}
		documentID := "doc_" + expected.SHA256[:32]
		document := fact.Document{ID: documentID, DepartmentID: department, Title: parsed.Title,
			DocumentType: "controlled_sample", SourceType: "gate_11a7", CreatedAt: now, UpdatedAt: now}
		version := fact.DocumentVersion{ID: expected.VersionID, DocumentID: documentID, Version: "controlled",
			Status: fact.VersionActive, SourceFilename: expected.Filename, SourceSHA256: expected.SHA256,
			CreatedAt: now, UpdatedAt: now, ActivatedAt: &now}
		for index, draft := range drafts {
			want := expected.Chunks[index]
			chunkID := chunker.StableChunkID(expected.VersionID, draft.ChunkIndex, draft.ContentHash)
			if chunkID != want.ID || draft.ContentHash != want.ContentHash {
				t.Fatalf("frozen chunk identity mismatch: %s chunk %d", expected.Filename, index)
			}
			chunk := fact.Chunk{ID: chunkID, DocumentID: documentID, VersionID: expected.VersionID,
				DepartmentID: department, ChunkIndex: draft.ChunkIndex, Title: draft.Title, Content: draft.Content,
				SectionPath: draft.SectionPath, PageStart: draft.PageStart, PageEnd: draft.PageEnd,
				ContentHash: draft.ContentHash, CharCount: utf8.RuneCountInString(draft.Content),
				Metadata: draft.Metadata, CreatedAt: now}
			validated[chunkID] = fact.ValidatedChunk{Chunk: chunk, Document: document, Version: version}
			indexed = append(indexed, publishing.IndexChunk{ChunkID: chunkID, DocumentID: documentID,
				VersionID: expected.VersionID, Department: department, Title: draft.Title, Content: draft.Content,
				SectionPath: draft.SectionPath, ChunkIndex: draft.ChunkIndex, PageStart: draft.PageStart,
				PageEnd: draft.PageEnd, ContentHash: draft.ContentHash, Status: fact.VersionActive,
				Metadata: draft.Metadata})
		}
	}
	return indexed, validated
}

type rerankerGateValidator struct {
	values   map[string]fact.ValidatedChunk
	rejected int
}

func (v *rerankerGateValidator) ValidateChunks(_ context.Context, ids []string,
	scope fact.ValidationScope) (map[string]fact.ValidatedChunk, error) {
	allowed := make(map[fact.DepartmentID]struct{}, len(scope.AllowedDepartments))
	for _, department := range scope.AllowedDepartments {
		allowed[department] = struct{}{}
	}
	result := make(map[string]fact.ValidatedChunk, len(ids))
	for _, id := range ids {
		value, exists := v.values[id]
		_, authorized := allowed[value.Chunk.DepartmentID]
		if !exists || !authorized || value.Version.Status != fact.VersionActive {
			v.rejected++
			continue
		}
		result[id] = value
	}
	return result, nil
}

type rerankerGateQueryEmbedder struct{ vectors map[string][]float32 }

func (e *rerankerGateQueryEmbedder) Dimension() int { return 1024 }

func (e *rerankerGateQueryEmbedder) Embed(_ context.Context, inputs []string) ([][]float32, error) {
	result := make([][]float32, 0, len(inputs))
	for _, input := range inputs {
		vector, ok := e.vectors[input]
		if !ok {
			return nil, fmt.Errorf("query vector cache miss")
		}
		result = append(result, append([]float32(nil), vector...))
	}
	return result, nil
}

func newRerankerGateService(t *testing.T, store campusretrieval.CandidateStore,
	validator campusretrieval.FactValidator, embedder embedding.Provider, ranker rerank.Reranker,
	mode campusretrieval.Mode, rerankTopK int) *campusretrieval.Service {
	t.Helper()
	service, err := campusretrieval.NewService(store, validator, embedder, ranker, campusretrieval.Config{
		Mode: mode, BM25TopK: 20, DenseTopK: 20, FusionTopK: 30, RerankTopK: rerankTopK,
		FinalTopN: 5, RRFK: 60, EmbeddingModel: "BAAI/bge-m3", EmbeddingDimension: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func loadRerankerGateCases(t *testing.T, repositoryRoot string) []campusevaluation.Case {
	t.Helper()
	file, err := os.Open(filepath.Join(repositoryRoot, "testdata/eval/real_document_qa.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	all, err := campusevaluation.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]campusevaluation.Case, len(all))
	for _, item := range all {
		byID[item.ID] = item
	}
	result := make([]campusevaluation.Case, 0, len(rerankerGateCaseIDs))
	for _, id := range rerankerGateCaseIDs {
		item, ok := byID[id]
		if !ok {
			t.Fatalf("fixed gate case %s is missing", id)
		}
		result = append(result, item)
	}
	return result
}

func assertIndexAbsent(t *testing.T, ctx context.Context, client elasticsearchplatform.Executor, index string) {
	t.Helper()
	response, err := client.Do(ctx, elasticsearchplatform.Request{Method: http.MethodHead, Path: "/" + index})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("temporary index already exists: status=%d", response.StatusCode)
	}
}

func gateResultIDs(values []campusretrieval.Result) []string {
	result := make([]string, 0, min(5, len(values)))
	for index, value := range values {
		if index == 5 {
			break
		}
		result = append(result, value.SourceFilename+":"+value.ChunkID[:12])
	}
	return result
}

func relevantRank(item campusevaluation.Case, values []campusretrieval.Result) int {
	for index, value := range values {
		if slices.Contains(item.RelevantFiles, value.SourceFilename) {
			return index + 1
		}
	}
	return 0
}

type rerankerGateOutput struct {
	Model                    string                              `json:"model"`
	Endpoint                 string                              `json:"endpoint"`
	DocumentCount            int                                 `json:"document_count"`
	ChunkCount               int                                 `json:"chunk_count"`
	EmbeddingCalls           int                                 `json:"embedding_calls"`
	DocumentEmbeddingLatency time.Duration                       `json:"document_embedding_latency_ns"`
	QueryEmbeddingLatency    time.Duration                       `json:"query_embedding_latency_ns"`
	IndexingLatency          time.Duration                       `json:"indexing_latency_ns"`
	Reranker                 rerank.ExternalStats                `json:"reranker"`
	Metrics                  map[string]campusevaluation.Metrics `json:"metrics"`
	Latency                  map[string]string                   `json:"latency"`
	Failures                 map[string]int                      `json:"failures"`
	ScopeLeakage             int                                 `json:"scope_leakage"`
	Results                  map[string][]rerankerGateCaseOutput `json:"results"`
}

type rerankerGateCaseOutput struct {
	ID           string            `json:"id"`
	Department   fact.DepartmentID `json:"department"`
	Top5         []string          `json:"top_5"`
	RelevantRank int               `json:"relevant_rank"`
}
