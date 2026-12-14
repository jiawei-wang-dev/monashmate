package evidence

import (
	"context"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func scopeTestProcessor(t *testing.T, v FactValidator) *Processor {
	t.Helper()
	p, err := NewProcessor(v, ScoringPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRetrievalValidationIsBoundToRequest(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	current := retrievalEvidence(now, "current", "library", "new rule", "booking")
	old := retrievalEvidence(now.Add(-time.Second), "old", "library", "old rule", "fee")
	// The prior result had no expiry. It was archived at rollover.
	stub := &validatorStub{}
	p := scopeTestProcessor(t, stub)
	report, err := p.Process(context.Background(), ProcessRequest{
		Evidence: []RawEvidence{old, current}, AllowedDepartments: []fact.DepartmentID{"library"}, AsOf: now,
		Requirements: []CoverageRequirement{{Key: "fee", Required: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if stub.calls != 1 || len(stub.ids) != 1 || stub.ids[0] != "old" || len(report.CitationAllowlist) != 1 ||
		report.CitationAllowlist[current.ID].ID != current.ID || report.Coverage.Complete {
		t.Fatalf("rechecked=%v, citations=%d, missing=%v", stub.ids, len(report.CitationAllowlist), report.Coverage.Missing)
	}
}

func TestRejectedDuplicateCannotSupplyClaimsOrBorrowValidation(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	valid := retrievalEvidence(now, "same", "library", "two hours", "duration")
	bad := retrievalEvidence(now, "same", "library", "free overnight", "fee")
	bad.Provenance = []Provenance{{Method: "legacy"}}
	outside := retrievalEvidence(now, "same", "staff", "staff fee", "fee")
	for name, items := range map[string][]RawEvidence{
		"unchecked first":   {bad, valid},
		"out of scope last": {valid, outside},
		"unchecked last":    {valid, bad},
	} {
		t.Run(name, func(t *testing.T) {
			stub := &validatorStub{items: map[string]fact.ValidatedChunk{"same": validatedChunk(valid)}}
			p := scopeTestProcessor(t, stub)
			report, err := p.Process(context.Background(), ProcessRequest{Evidence: items,
				AllowedDepartments: []fact.DepartmentID{"library"}, AsOf: now, Requirements: []CoverageRequirement{{Key: "fee", Required: true}}})
			if err != nil {
				t.Fatal(err)
			}
			got := report.CitationAllowlist[valid.ID]
			if got.Content != valid.Content || report.Coverage.Complete || len(report.RejectedEvidence) != 1 {
				t.Fatalf("selected=%q, covered=%v, rejected=%d", got.Content, report.Coverage.Satisfied, len(report.RejectedEvidence))
			}
		})
	}
}

func TestRetrievalRequiresDepartment(t *testing.T) {
	now := time.Now().UTC()
	item := retrievalEvidence(now, "missing", "", "sample", "fee")
	p := scopeTestProcessor(t, nil)
	report, err := p.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{item}, AllowedDepartments: []fact.DepartmentID{"library"}, AsOf: now})
	if err != nil || len(report.CitationAllowlist) != 0 || len(report.RejectedEvidence) != 1 || report.RejectedEvidence[0].Reason != RejectMissingProvenance {
		t.Fatalf("unscoped retrieval: citations=%d err=%v", len(report.CitationAllowlist), err)
	}
}

func TestRevalidatedRetrievalUsesFactSource(t *testing.T) {
	now := time.Now().UTC()
	raw := retrievalEvidence(now, "same", "library", "two hours", "duration")
	raw.Provenance = []Provenance{{Method: "legacy"}}
	raw.Metadata = map[string]any{"chunk_index": 42, "source_url": "https://www.monash.edu/other", "authority": "wrong"}
	value := validatedChunk(raw)
	value.Chunk.ChunkIndex = 7
	value.Chunk.Title = "Section"
	value.Document.Title = "Study guide"
	value.Chunk.Metadata = map[string]any{"source_url": "https://www.monash.edu/library"}
	stub := &validatorStub{items: map[string]fact.ValidatedChunk{"same": value}}
	p := scopeTestProcessor(t, stub)
	report, err := p.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{raw, raw}, AllowedDepartments: []fact.DepartmentID{"library"}, AsOf: now})
	if err != nil {
		t.Fatal(err)
	}
	got := report.CitationAllowlist[raw.ID]
	if got.Title != "Study guide" || got.Metadata["chunk_index"] != 7 || got.Metadata["source_url"] != value.Chunk.Metadata["source_url"] || got.Metadata["authority"] != nil {
		t.Fatalf("revalidated title=%q, metadata=%v", got.Title, got.Metadata)
	}
	if stub.calls != 1 || len(stub.ids) != 1 || raw.Metadata["chunk_index"] != 42 || value.Chunk.Metadata["chunk_index"] != nil {
		t.Fatalf("batch or input mutated, calls=%d ids=%v", stub.calls, stub.ids)
	}
}

func TestRetrievalRejectsContentDriftAfterValidation(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	valid := retrievalEvidence(now, "current", "library", "提前三天预约。", "booking")
	drifted := valid
	drifted.Content = "提前七天预约。"
	p := scopeTestProcessor(t, nil)
	report, err := p.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{drifted, valid}, AllowedDepartments: []fact.DepartmentID{"library"}, AsOf: now})
	if err != nil {
		t.Fatal(err)
	}
	if got := report.CitationAllowlist[valid.ID]; got.Content != valid.Content || len(report.RejectedEvidence) != 1 || report.RejectedEvidence[0].Reason != RejectContentMismatch {
		t.Fatalf("selected %q, want only the verified content %q", got.Content, valid.Content)
	}
}

func TestRetrievalHashPreservesOriginalBytes(t *testing.T) {
	now := time.Now().UTC()
	p := scopeTestProcessor(t, nil)
	value := retrievalEvidence(now, "padded", "library", "  Booking window\n", "booking")
	blank := retrievalEvidence(now, "blank", "library", "  \n", "booking")
	report, err := p.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{value, blank}, AllowedDepartments: []fact.DepartmentID{"library"}, AsOf: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.ValidEvidence) != 1 || report.ValidEvidence[0].Content != value.Content || len(report.RejectedEvidence) != 1 || report.RejectedEvidence[0].Reason != RejectMissingProvenance {
		t.Fatalf("expected one intact, non-blank source; valid=%d rejected=%d", len(report.ValidEvidence), len(report.RejectedEvidence))
	}
}
