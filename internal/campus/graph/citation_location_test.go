package campusgraph

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

func TestVerifiedAnswerUsesRetrievedChunkIndex(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		index    int
		metadata map[string]any
	}{
		{"no metadata", 7, nil},
		{"conflicting metadata", 7, map[string]any{"chunk_index": "42"}},
		{"first chunk", 0, map[string]any{"chunk_index": 42}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := "Reserve a study room up to three days in advance."
			rows := evidence.FromRetrieval([]retrieval.Result{{DocumentID: "guide", VersionID: "v2", ChunkID: "room",
				ChunkIndex: tc.index, VersionStatus: fact.VersionActive, DepartmentID: "library", Title: "Study guide",
				Content: text, ContentHash: fmt.Sprintf("%x", sha256.Sum256([]byte(text))), Metadata: tc.metadata,
				FactValidation: retrieval.FactValidationProvenance{Validated: true, Validator: retrieval.FactValidatorMySQLBatch, ValidatedAt: now}}}, "booking")
			p, err := evidence.NewProcessor(nil, evidence.ScoringPolicy{})
			if err != nil {
				t.Fatal(err)
			}
			report, err := p.Process(context.Background(), evidence.ProcessRequest{Evidence: rows, AllowedDepartments: []fact.DepartmentID{"library"}, AsOf: now})
			if err != nil {
				t.Fatal(err)
			}
			draft := AnswerDraft{Claims: []Claim{{Text: "Three days.", EvidenceIDs: []evidence.EvidenceID{rows[0].ID}}}}
			answer, cites := renderVerifiedAnswer(draft, report.CitationAllowlist, nil)
			if answer != "Three days. [E1]" || len(cites) != 1 || cites[0].Snippet != text || cites[0].ChunkIndex != tc.index {
				t.Fatalf("expected index %d; answer=%q, citations=%+v", tc.index, answer, cites)
			}
		})
	}
}
