package evidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

type validatorStub struct {
	calls int
	ids   []string
	items map[string]fact.ValidatedChunk
}

func (v *validatorStub) ValidateChunks(_ context.Context, ids []string, _ fact.ValidationScope) (map[string]fact.ValidatedChunk, error) {
	v.calls++
	v.ids = append([]string(nil), ids...)
	return v.items, nil
}

func TestProcessorGovernancePipeline(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	valid := retrievalEvidence(now, "chunk-1", "dept-1", "answer", "required")
	duplicate := valid
	duplicate.Provenance = append(duplicate.Provenance, Provenance{Method: "second_path"})
	future := retrievalEvidence(now, "chunk-2", "dept-1", "future", "required")
	futureAt := now.Add(time.Hour)
	future.EffectiveAt = &futureAt
	wrongDepartment := retrievalEvidence(now, "chunk-3", "dept-2", "wrong", "required")
	userMemory := RawEvidence{SourceType: SourceUserMemory, SourceID: "memory-1", Content: "remembered"}

	processor, err := NewProcessor(nil, ScoringPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	report, err := processor.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{valid, duplicate, future, wrongDepartment, userMemory},
		AllowedDepartments: []fact.DepartmentID{"dept-1"}, AsOf: now,
		Requirements: []CoverageRequirement{{Key: "required", Required: true, DepartmentID: "dept-1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.ValidEvidence) != 1 || len(report.RejectedEvidence) != 4 {
		t.Fatalf("unexpected governance result: valid=%d rejected=%#v", len(report.ValidEvidence), report.RejectedEvidence)
	}
	if !report.ValidEvidence[0].Citable || len(report.CitationAllowlist) != 1 || !report.Coverage.Complete {
		t.Fatalf("valid evidence should be citable and satisfy coverage: %#v", report)
	}
	if len(report.ValidEvidence[0].Provenance) != 2 {
		t.Fatalf("duplicate provenance was not merged: %#v", report.ValidEvidence[0].Provenance)
	}
	if report.DisplayCitations["E1"] != valid.ID {
		t.Fatalf("display citation must map to stable ID: %#v", report.DisplayCitations)
	}
}

func TestProcessorBatchValidatesUntrustedRetrievalExactlyOnce(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	first := retrievalEvidence(now, "chunk-1", "dept-1", "one", "one")
	second := retrievalEvidence(now, "chunk-2", "dept-1", "two", "two")
	first.Provenance, second.Provenance = []Provenance{{Method: "legacy"}}, []Provenance{{Method: "legacy"}}
	stub := &validatorStub{items: map[string]fact.ValidatedChunk{
		"chunk-1": validatedChunk(first), "chunk-2": validatedChunk(second),
	}}
	processor, _ := NewProcessor(stub, ScoringPolicy{})
	report, err := processor.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{first, second},
		AllowedDepartments: []fact.DepartmentID{"dept-1"}, AsOf: now})
	if err != nil {
		t.Fatal(err)
	}
	if stub.calls != 1 || len(stub.ids) != 2 || len(report.ValidEvidence) != 2 {
		t.Fatalf("expected one batch validation: calls=%d ids=%v report=%#v", stub.calls, stub.ids, report)
	}
}

func TestProcessorRejectsFactContentMismatch(t *testing.T) {
	now := time.Now().UTC()
	item := retrievalEvidence(now, "chunk-1", "dept-1", "tampered", "answer")
	item.Provenance = []Provenance{{Method: "legacy"}}
	authoritative := item
	authoritative.Content = "authoritative"
	authoritative.ContentHash = hashOf(authoritative.Content)
	stub := &validatorStub{items: map[string]fact.ValidatedChunk{"chunk-1": validatedChunk(authoritative)}}
	processor, _ := NewProcessor(stub, ScoringPolicy{})
	report, err := processor.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{item},
		AllowedDepartments: []fact.DepartmentID{"dept-1"}, AsOf: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.ValidEvidence) != 0 || len(report.RejectedEvidence) != 1 || report.RejectedEvidence[0].Reason != RejectContentMismatch {
		t.Fatalf("tampered evidence was not rejected: %#v", report)
	}
}

func TestProcessorRejectsRetrievalProvenanceMismatch(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		mutate func(*RawEvidence)
	}{
		{name: "unknown source document", mutate: func(item *RawEvidence) { item.DocumentID = "doc-unknown" }},
		{name: "wrong authoritative department", mutate: func(item *RawEvidence) { item.DepartmentID = "dept-2" }},
		{name: "forged page", mutate: func(item *RawEvidence) { page := 99; item.PageStart, item.PageEnd = &page, &page }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			item := retrievalEvidence(now, "chunk-1", "dept-1", "answer", "answer")
			page := 3
			item.PageStart, item.PageEnd = &page, &page
			authoritative := validatedChunk(item)
			item.Provenance = []Provenance{{Method: "legacy"}}
			test.mutate(&item)
			stub := &validatorStub{items: map[string]fact.ValidatedChunk{"chunk-1": authoritative}}
			processor, _ := NewProcessor(stub, ScoringPolicy{})
			report, err := processor.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{item},
				AllowedDepartments: []fact.DepartmentID{"dept-1", "dept-2"}, AsOf: now})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.ValidEvidence) != 0 || len(report.RejectedEvidence) != 1 ||
				report.RejectedEvidence[0].Reason != RejectContentMismatch {
				t.Fatalf("provenance mismatch was not rejected: %#v", report)
			}
		})
	}
}

func TestProcessorHardValidationRejectReasons(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	expired := now
	tests := []struct {
		name   string
		mutate func(*RawEvidence)
		reason RejectReason
	}{
		{name: "invalid source", mutate: func(item *RawEvidence) { item.SourceType = "unknown" }, reason: RejectInvalidSource},
		{name: "wrong department", mutate: func(item *RawEvidence) { item.DepartmentID = "dept-2" }, reason: RejectScopeDenied},
		{name: "archived", mutate: func(item *RawEvidence) { item.VersionStatus = fact.VersionArchived }, reason: RejectInvalidVersion},
		{name: "pending", mutate: func(item *RawEvidence) { item.VersionStatus = fact.VersionPending }, reason: RejectInvalidVersion},
		{name: "expired", mutate: func(item *RawEvidence) { item.ExpiresAt = &expired }, reason: RejectExpired},
		{name: "future effective", mutate: func(item *RawEvidence) { item.EffectiveAt = &future }, reason: RejectNotEffective},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			item := retrievalEvidence(now, "chunk-1", "dept-1", "answer", "answer")
			test.mutate(&item)
			processor, _ := NewProcessor(nil, ScoringPolicy{})
			report, err := processor.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{item},
				AllowedDepartments: []fact.DepartmentID{"dept-1"}, AsOf: now})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.ValidEvidence) != 0 || len(report.RejectedEvidence) != 1 || report.RejectedEvidence[0].Reason != test.reason {
				t.Fatalf("unexpected hard-validation result: %#v", report)
			}
		})
	}
}

func TestLowQualityEvidenceIsValidButNotCitable(t *testing.T) {
	now := time.Now().UTC()
	item := retrievalEvidence(now, "chunk-1", "dept-1", "answer", "answer")
	low := 0.0
	item.RetrievalScores = RetrievalScores{RerankScore: &low}
	processor, err := NewProcessor(nil, ScoringPolicy{RelevanceWeight: 1, HighThreshold: .8,
		MediumThreshold: .6, MinimumCitable: EvidenceLevelMedium})
	if err != nil {
		t.Fatal(err)
	}
	report, err := processor.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{item},
		AllowedDepartments: []fact.DepartmentID{"dept-1"}, AsOf: now,
		Requirements: []CoverageRequirement{{Key: "answer", Required: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.ValidEvidence) != 1 || report.ValidEvidence[0].Citable || len(report.CitationAllowlist) != 0 || report.Coverage.Complete {
		t.Fatalf("low evidence must remain traceable but cannot be cited or satisfy coverage: %#v", report)
	}
}

func TestScoreHasFourDimensionsAndNoSeverity(t *testing.T) {
	now := time.Now().UTC()
	item := retrievalEvidence(now, "chunk-1", "dept-1", "answer", "answer")
	item.DocumentType, item.DocumentSourceType = "policy", "official"
	rerank := .9
	item.RetrievalScores.RerankScore = &rerank
	processor, _ := NewProcessor(nil, ScoringPolicy{})
	report, err := processor.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{item}, AllowedDepartments: []fact.DepartmentID{"dept-1"}, AsOf: now})
	if err != nil {
		t.Fatal(err)
	}
	score := report.ValidEvidence[0].Score
	if score.Relevance != .9 || score.Authority != .95 || score.Freshness != .9 || score.Confidence != .95 || score.Final != .9225 {
		t.Fatalf("unexpected four-dimensional score: %#v", score)
	}
	if report.ValidEvidence[0].Level != EvidenceLevelHigh {
		t.Fatalf("expected high evidence: %#v", report.ValidEvidence[0])
	}
}

func TestCitationValidationRejectsFakeAndDuplicateIDs(t *testing.T) {
	allowedID := EvidenceID("EV-allowed")
	result := ValidateCitations([]EvidenceID{allowedID, allowedID, "EV-fake", ""}, CitationAllowlist{allowedID: {}})
	if len(result.Valid) != 1 || len(result.Duplicates) != 1 || len(result.Invalid) != 2 {
		t.Fatalf("unexpected citation validation: %#v", result)
	}
}

func TestProcessorRejectsToolEvidenceWithoutDepartment(t *testing.T) {
	now := time.Now().UTC()
	item, err := FromTool(ToolEvidenceInput{ToolName: "calendar", ResourceID: "event-1",
		Content: "deadline", ObservedAt: now, RequirementKeys: []string{"deadline"}})
	if err != nil {
		t.Fatal(err)
	}
	processor, _ := NewProcessor(nil, ScoringPolicy{})
	report, err := processor.Process(context.Background(), ProcessRequest{Evidence: []RawEvidence{item},
		AllowedDepartments: []fact.DepartmentID{fact.DepartmentZFXY}, AsOf: now,
		Requirements: []CoverageRequirement{{Key: "deadline", Required: true, DepartmentID: fact.DepartmentZFXY}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.ValidEvidence) != 0 || len(report.RejectedEvidence) != 1 ||
		report.RejectedEvidence[0].Reason != RejectMissingProvenance || report.Coverage.Complete {
		t.Fatalf("department-less tool evidence was accepted: %#v", report)
	}
}

func retrievalEvidence(now time.Time, chunk string, department fact.DepartmentID, content, requirement string) RawEvidence {
	bm25 := 4.0
	return RawEvidence{ID: RetrievalEvidenceID("version-1", chunk), SourceType: SourceRetrieval, SourceID: chunk,
		DocumentID: "doc-1", VersionID: "version-1", VersionStatus: fact.VersionActive, ChunkID: chunk,
		DepartmentID: department, DocumentType: "controlled_sample", Content: content, ContentHash: hashOf(content),
		Provenance:      []Provenance{{Method: "campus_retrieval", Validator: retrieval.FactValidatorMySQLBatch, Validated: true, ValidatedAt: now}},
		RetrievalScores: RetrievalScores{BM25Score: &bm25}, RequirementKeys: []string{requirement}}
}

func validatedChunk(item RawEvidence) fact.ValidatedChunk {
	return fact.ValidatedChunk{Chunk: fact.Chunk{ID: item.ChunkID, DocumentID: item.DocumentID, VersionID: item.VersionID,
		DepartmentID: item.DepartmentID, Title: item.Title, Content: item.Content, ContentHash: item.ContentHash,
		SectionPath: append([]string(nil), item.SectionPath...), PageStart: item.PageStart, PageEnd: item.PageEnd},
		Document: fact.Document{ID: item.DocumentID, DepartmentID: item.DepartmentID},
		Version:  fact.DocumentVersion{ID: item.VersionID, DocumentID: item.DocumentID, Status: fact.VersionActive}}
}

func hashOf(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
