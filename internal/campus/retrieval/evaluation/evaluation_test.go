package evaluation

import (
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

func TestLoadAndCalculateByAuthoritativeSourceFilename(t *testing.T) {
	cases, err := Load(strings.NewReader(`[{"id":"one","dept_id":"dept_jwc","query":"q","relevant_files":["policy.docx"],"expected_terms":["term"]}]`))
	if err != nil {
		t.Fatal(err)
	}
	metrics := Calculate(cases, map[string][]retrieval.Result{"one": {
		{SourceFilename: "other.docx"}, {SourceFilename: "policy.docx"},
	}})
	if metrics.RecallAt5 != 1 || metrics.MRR != .5 || metrics.NDCGAt5 == nil || *metrics.NDCGAt5 <= 0 || *metrics.NDCGAt5 >= 1 {
		t.Fatalf("metrics = %#v", metrics)
	}
}

func TestCalculateOmitsNDCGWithoutExplicitJudgments(t *testing.T) {
	metrics := Calculate([]Case{{ID: "one"}}, map[string][]retrieval.Result{"one": nil})
	if metrics.NDCGAt5 != nil {
		t.Fatalf("NDCG without judgments = %#v", metrics.NDCGAt5)
	}
}

func TestCalculateNDCGDoesNotDoubleCountChunksFromOneFile(t *testing.T) {
	metrics := Calculate([]Case{{ID: "one", RelevantFiles: []string{"a", "b"}}}, map[string][]retrieval.Result{"one": {
		{SourceFilename: "a"}, {SourceFilename: "a"}, {SourceFilename: "b"},
	}})
	if metrics.NDCGAt5 == nil || *metrics.NDCGAt5 >= 1 {
		t.Fatalf("duplicate file inflated NDCG = %#v", metrics)
	}
}
