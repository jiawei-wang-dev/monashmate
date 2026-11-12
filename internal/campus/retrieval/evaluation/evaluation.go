package evaluation

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

type Case struct {
	ID            string            `json:"id"`
	DepartmentID  fact.DepartmentID `json:"dept_id"`
	Query         string            `json:"query"`
	RelevantFiles []string          `json:"relevant_files"`
	ExpectedTerms []string          `json:"expected_terms"`
}

type Metrics struct {
	Cases     int      `json:"cases"`
	RecallAt5 float64  `json:"recall_at_5"`
	MRR       float64  `json:"mrr"`
	NDCGAt5   *float64 `json:"ndcg_at_5,omitempty"`
}

func Load(reader io.Reader) ([]Case, error) {
	var cases []Case
	decoder := json.NewDecoder(reader)
	if err := decoder.Decode(&cases); err != nil {
		return nil, fmt.Errorf("decode campus retrieval evaluation cases: %w", err)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("campus retrieval evaluation dataset is empty")
	}
	return cases, nil
}

func Calculate(cases []Case, results map[string][]retrieval.Result) Metrics {
	metrics := Metrics{Cases: len(cases)}
	if len(cases) == 0 {
		return metrics
	}
	hits := 0
	reciprocalRank := 0.0
	ndcgTotal := 0.0
	ndcgAvailable := true
	for _, item := range cases {
		if len(item.RelevantFiles) == 0 {
			ndcgAvailable = false
		}
		rank := FirstRelevantRank(item, results[item.ID])
		if rank > 0 && rank <= 5 {
			hits++
		}
		if rank > 0 {
			reciprocalRank += 1 / float64(rank)
		}
		if len(item.RelevantFiles) > 0 {
			ndcgTotal += ndcgAt5(item.RelevantFiles, results[item.ID])
		}
	}
	metrics.RecallAt5 = float64(hits) / float64(len(cases))
	metrics.MRR = reciprocalRank / float64(len(cases))
	if ndcgAvailable {
		value := ndcgTotal / float64(len(cases))
		metrics.NDCGAt5 = &value
	}
	return metrics
}

// FirstRelevantRank returns the one-based rank, or zero when no judged file was retrieved.
func FirstRelevantRank(item Case, results []retrieval.Result) int {
	for index, result := range results {
		if slices.Contains(item.RelevantFiles, result.SourceFilename) {
			return index + 1
		}
	}
	return 0
}

// ndcgAt5 uses the dataset's explicit relevant_files entries as binary
// relevance judgments. Repeated chunks from one file only receive relevance
// credit once, so a single long document cannot inflate the score.
func ndcgAt5(relevantFiles []string, results []retrieval.Result) float64 {
	seen := make(map[string]struct{}, 5)
	dcg := 0.0
	for index, result := range results {
		if index == 5 {
			break
		}
		if !slices.Contains(relevantFiles, result.SourceFilename) {
			continue
		}
		if _, exists := seen[result.SourceFilename]; exists {
			continue
		}
		seen[result.SourceFilename] = struct{}{}
		dcg += 1 / math.Log2(float64(index)+2)
	}
	ideal := 0.0
	for index := 0; index < min(len(relevantFiles), 5); index++ {
		ideal += 1 / math.Log2(float64(index)+2)
	}
	if ideal == 0 {
		return 0
	}
	return dcg / ideal
}
