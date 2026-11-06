package ingestion

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/baseline"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	campusretrieval "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	campusevaluation "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval/evaluation"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
)

func TestRealSiliconFlowRerankerQualitySample(t *testing.T) {
	if os.Getenv("WATCHOPS_RERANK_QUALITY_GATE") != "1" {
		t.Skip("real reranker quality sample requires WATCHOPS_RERANK_QUALITY_GATE=1")
	}
	apiKey := strings.TrimSpace(os.Getenv("SILICONFLOW_API_KEY"))
	assetRoot := strings.TrimSpace(os.Getenv("WATCHOPS_CAMPUS_ASSET_ROOT"))
	python := strings.TrimSpace(os.Getenv("WATCHOPS_CAMPUS_PARSER_PYTHON"))
	if apiKey == "" || assetRoot == "" || python == "" {
		t.Fatal("quality sample requires API key, controlled asset root, and parser Python")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	repositoryRoot := ingestionRepositoryRoot(t)
	manifest := loadControlledBaseline(t, repositoryRoot)
	chunks, validated := buildRerankerGateCorpus(t, ctx, repositoryRoot, assetRoot, python, manifest)
	if len(chunks) != 25 || len(validated) != 25 {
		t.Fatalf("controlled corpus=%d chunks/%d validated, want 25/25", len(chunks), len(validated))
	}

	cases := rerankerQualityCases()
	qaByID := make(map[string]campusevaluation.Case)
	for _, item := range loadAllRerankerGateCases(t, repositoryRoot) {
		qaByID[item.ID] = item
	}
	chunkByPrefix := indexChunksByPrefix(chunks)
	ranker, err := rerank.NewExternal(rerank.ExternalConfig{BaseURL: "https://api.siliconflow.cn/v1",
		APIKey: apiKey, Model: "BAAI/bge-reranker-v2-m3", Timeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}

	before := make(map[string][]campusretrieval.Result, len(cases))
	after := make(map[string][]campusretrieval.Result, len(cases))
	outputs := make([]rerankerQualityCaseOutput, 0, len(cases))
	latencies := make([]time.Duration, 0, len(cases))
	for _, plan := range cases {
		qa, ok := qaByID[plan.ID]
		if !ok {
			t.Fatalf("QA %q is absent from the frozen dataset", plan.ID)
		}
		candidates, baselineResults := qualityCandidates(t, plan, chunkByPrefix, validated)
		before[plan.ID] = baselineResults
		started := time.Now()
		ranked, rerankErr := ranker.Rerank(ctx, qa.Query, candidates, len(candidates))
		latency := time.Since(started)
		if rerankErr != nil {
			t.Fatalf("rerank %s: %v", plan.ID, rerankErr)
		}
		latencies = append(latencies, latency)
		afterResults := qualityResults(t, ranked, validated)
		after[plan.ID] = afterResults
		if !sameResultSet(baselineResults, afterResults) {
			t.Fatalf("reranker changed candidate set for %s", plan.ID)
		}
		for _, result := range afterResults {
			if result.DepartmentID != qa.DepartmentID || !result.FactValidation.Validated ||
				result.Metadata["content_hash"] != result.ContentHash {
				t.Fatalf("scope or evidence integrity failure for %s: %#v", plan.ID, result)
			}
		}
		outputs = append(outputs, rerankerQualityCaseOutput{ID: plan.ID, SelectionReason: plan.SelectionReason,
			Before: qualityRanks(baselineResults), After: qualityRanks(afterResults),
			BeforeRelevantRanks: relevantDocumentRanks(qa.RelevantFiles, baselineResults),
			AfterRelevantRanks:  relevantDocumentRanks(qa.RelevantFiles, afterResults),
			LatencyMS:           float64(latency) / float64(time.Millisecond)})
	}

	selectedQA := make([]campusevaluation.Case, 0, len(cases))
	for _, plan := range cases {
		selectedQA = append(selectedQA, qaByID[plan.ID])
	}
	stats := ranker.Snapshot()
	if stats.Calls != 3 || stats.Successes != 3 || stats.Failures != 0 {
		t.Fatalf("provider stats=%#v", stats)
	}
	result := rerankerQualityOutput{
		Model: "BAAI/bge-reranker-v2-m3", Requests: stats.Calls, Successes: stats.Successes,
		Failures: stats.Failures, InputTokens: stats.InputTokens, OutputTokens: stats.OutputTokens,
		AverageLatencyMS: averageMilliseconds(latencies), P95LatencyMS: p95Milliseconds(latencies),
		BeforeMetrics:      campusevaluation.Calculate(selectedQA, before),
		AfterMetrics:       campusevaluation.Calculate(selectedQA, after),
		BeforePrecisionAt5: precisionAt5(selectedQA, before), AfterPrecisionAt5: precisionAt5(selectedQA, after),
		Cases: outputs,
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("GATE11B2_RESULT=%s", encoded)
}

type rerankerQualityPlan struct {
	ID              string
	SelectionReason string
	ChunkPrefixes   []string
}

func rerankerQualityCases() []rerankerQualityPlan {
	return []rerankerQualityPlan{
		{ID: "zf-luggage-valuables", SelectionReason: "single relevant document already at rank 1",
			ChunkPrefixes: []string{"3dffe98b", "28e6cd7b", "38b140f6", "64e23ca9", "4de65bac"}},
		{ID: "zf-literature-count", SelectionReason: "passage-order sensitivity within mixed relevant and irrelevant chunks",
			ChunkPrefixes: []string{"3838a11a", "28e6cd7b", "38b140f6", "64e23ca9", "e293011f"}},
		{ID: "hq-emergency-phone", SelectionReason: "two explicitly relevant documents",
			ChunkPrefixes: []string{"d17d7bdf", "55de33d3", "935d8315", "9ae2262a", "6e66960a"}},
	}
}

func loadControlledBaseline(t *testing.T, repositoryRoot string) baseline.Manifest {
	t.Helper()
	manifest, err := baseline.Load(filepath.Join(repositoryRoot,
		"docs/migration/baselines/campus-retrieval-bge-m3-gate-11a67-25c.json"))
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

func loadAllRerankerGateCases(t *testing.T, repositoryRoot string) []campusevaluation.Case {
	t.Helper()
	file, err := os.Open(filepath.Join(repositoryRoot, "testdata/eval/real_document_qa.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	cases, err := campusevaluation.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

func indexChunksByPrefix(chunks []publishing.IndexChunk) map[string]publishing.IndexChunk {
	result := make(map[string]publishing.IndexChunk, len(chunks))
	for _, chunk := range chunks {
		stableID := strings.TrimPrefix(chunk.ChunkID, "chk_")
		result[stableID[:8]] = chunk
	}
	return result
}

func qualityCandidates(t *testing.T, plan rerankerQualityPlan, chunks map[string]publishing.IndexChunk,
	validated map[string]fact.ValidatedChunk) ([]rerank.Candidate, []campusretrieval.Result) {
	t.Helper()
	candidates := make([]rerank.Candidate, 0, len(plan.ChunkPrefixes))
	results := make([]campusretrieval.Result, 0, len(plan.ChunkPrefixes))
	for _, prefix := range plan.ChunkPrefixes {
		chunk, ok := chunks[prefix]
		if !ok {
			t.Fatalf("frozen candidate prefix %q is absent", prefix)
		}
		value, ok := validated[chunk.ChunkID]
		if !ok {
			t.Fatalf("frozen candidate %q is not authoritative", chunk.ChunkID)
		}
		metadata := map[string]any{"content_hash": value.Chunk.ContentHash,
			"department_id": string(value.Chunk.DepartmentID), "source_filename": value.Version.SourceFilename}
		candidates = append(candidates, rerank.Candidate{ID: chunk.ChunkID, ChunkID: chunk.ChunkID,
			DocumentID: chunk.DocumentID, Title: value.Chunk.Title, Content: value.Chunk.Content, Metadata: metadata})
		results = append(results, qualityResult(value, metadata, "", nil))
	}
	return candidates, results
}

func qualityResults(t *testing.T, ranked []rerank.Result,
	validated map[string]fact.ValidatedChunk) []campusretrieval.Result {
	t.Helper()
	results := make([]campusretrieval.Result, 0, len(ranked))
	for _, item := range ranked {
		value, ok := validated[item.Candidate.ChunkID]
		if !ok {
			t.Fatalf("reranker returned unknown chunk %q", item.Candidate.ChunkID)
		}
		score := item.Score
		results = append(results, qualityResult(value, item.Candidate.Metadata, item.Provider, &score))
	}
	return results
}

func qualityResult(value fact.ValidatedChunk, metadata map[string]any, provider string,
	score *float64) campusretrieval.Result {
	return campusretrieval.Result{ChunkID: value.Chunk.ID, DocumentID: value.Document.ID,
		VersionID: value.Version.ID, SourceFilename: value.Version.SourceFilename,
		DepartmentID: value.Chunk.DepartmentID, Title: value.Chunk.Title, Content: value.Chunk.Content,
		ContentHash: value.Chunk.ContentHash, Metadata: metadata, RerankProvider: provider,
		RerankScore: score, FactValidation: campusretrieval.FactValidationProvenance{Validated: true,
			Validator: campusretrieval.FactValidatorMySQLBatch, ValidatedAt: time.Now().UTC()}}
}

func sameResultSet(left, right []campusretrieval.Result) bool {
	if len(left) != len(right) {
		return false
	}
	ids := make(map[string]struct{}, len(left))
	for _, item := range left {
		ids[item.ChunkID] = struct{}{}
	}
	for _, item := range right {
		if _, ok := ids[item.ChunkID]; !ok {
			return false
		}
	}
	return true
}

func qualityRanks(results []campusretrieval.Result) []string {
	values := make([]string, 0, len(results))
	for _, item := range results {
		values = append(values, item.ChunkID[:12]+":"+item.SourceFilename)
	}
	return values
}

func relevantDocumentRanks(relevant []string, results []campusretrieval.Result) map[string]int {
	ranks := make(map[string]int, len(relevant))
	for _, filename := range relevant {
		ranks[filename] = 0
	}
	for index, result := range results {
		if rank, ok := ranks[result.SourceFilename]; ok && rank == 0 {
			ranks[result.SourceFilename] = index + 1
		}
	}
	return ranks
}

func precisionAt5(cases []campusevaluation.Case, values map[string][]campusretrieval.Result) float64 {
	total := 0.0
	for _, item := range cases {
		relevant := make(map[string]struct{}, len(item.RelevantFiles))
		for _, filename := range item.RelevantFiles {
			relevant[filename] = struct{}{}
		}
		hits := 0
		limit := min(5, len(values[item.ID]))
		for _, result := range values[item.ID][:limit] {
			if _, ok := relevant[result.SourceFilename]; ok {
				hits++
			}
		}
		total += float64(hits) / 5
	}
	return total / float64(len(cases))
}

func averageMilliseconds(values []time.Duration) float64 {
	var total time.Duration
	for _, value := range values {
		total += value
	}
	return float64(total) / float64(len(values)) / float64(time.Millisecond)
}

func p95Milliseconds(values []time.Duration) float64 {
	ordered := append([]time.Duration(nil), values...)
	sort.Slice(ordered, func(left, right int) bool { return ordered[left] < ordered[right] })
	index := int(math.Ceil(.95*float64(len(ordered)))) - 1
	return float64(ordered[index]) / float64(time.Millisecond)
}

type rerankerQualityCaseOutput struct {
	ID                  string         `json:"id"`
	SelectionReason     string         `json:"selection_reason"`
	Before              []string       `json:"before"`
	After               []string       `json:"after"`
	BeforeRelevantRanks map[string]int `json:"before_relevant_ranks"`
	AfterRelevantRanks  map[string]int `json:"after_relevant_ranks"`
	LatencyMS           float64        `json:"latency_ms"`
}

type rerankerQualityOutput struct {
	Model              string                      `json:"model"`
	Requests           int                         `json:"requests"`
	Successes          int                         `json:"successes"`
	Failures           int                         `json:"failures"`
	InputTokens        int                         `json:"input_tokens"`
	OutputTokens       int                         `json:"output_tokens"`
	AverageLatencyMS   float64                     `json:"average_latency_ms"`
	P95LatencyMS       float64                     `json:"p95_latency_ms"`
	BeforeMetrics      campusevaluation.Metrics    `json:"before_metrics"`
	AfterMetrics       campusevaluation.Metrics    `json:"after_metrics"`
	BeforePrecisionAt5 float64                     `json:"before_precision_at_5"`
	AfterPrecisionAt5  float64                     `json:"after_precision_at_5"`
	Cases              []rerankerQualityCaseOutput `json:"cases"`
}
