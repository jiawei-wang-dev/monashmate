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
	if metrics.RecallAt5 != 1 || metrics.MRR != .5 {
		t.Fatalf("metrics = %#v", metrics)
	}
}
