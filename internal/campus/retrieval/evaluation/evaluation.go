package evaluation

import (
	"encoding/json"
	"fmt"
	"io"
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
	Cases     int     `json:"cases"`
	RecallAt5 float64 `json:"recall_at_5"`
	MRR       float64 `json:"mrr"`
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
	for _, item := range cases {
		rank := 0
		for index, result := range results[item.ID] {
			if slices.Contains(item.RelevantFiles, result.SourceFilename) {
				rank = index + 1
				break
			}
		}
		if rank > 0 && rank <= 5 {
			hits++
		}
		if rank > 0 {
			reciprocalRank += 1 / float64(rank)
		}
	}
	metrics.RecallAt5 = float64(hits) / float64(len(cases))
	metrics.MRR = reciprocalRank / float64(len(cases))
	return metrics
}
