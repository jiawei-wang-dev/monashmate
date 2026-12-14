package evidence

import (
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

func TestRetrievalEvidenceIDIsStableAndVersionAware(t *testing.T) {
	first := RetrievalEvidenceID("version-1", "chunk-1")
	if first != RetrievalEvidenceID("version-1", "chunk-1") {
		t.Fatal("same version and chunk must produce the same evidence ID")
	}
	if first == RetrievalEvidenceID("version-2", "chunk-1") {
		t.Fatal("a new authoritative version must produce a new evidence ID")
	}
}

func TestFromRetrievalPreservesAuthoritativeFields(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	bm25, rank := 4.2, 1
	items := FromRetrieval([]retrieval.Result{{ChunkID: "chunk-1", DocumentID: "doc-1", VersionID: "version-1",
		SourceFilename: "policy.pdf", DocumentType: "policy", DocumentSourceType: "official",
		VersionStatus: fact.VersionActive, DepartmentID: "dept-1", Content: "authoritative text",
		ContentHash: hashOf("authoritative text"), BM25Score: &bm25, BM25Rank: &rank,
		FactValidation: retrieval.FactValidationProvenance{Validated: true, Validator: retrieval.FactValidatorMySQLBatch, ValidatedAt: now}}}, "fees")
	if len(items) != 1 || items[0].DocumentType != "policy" || items[0].RetrievalScores.BM25Rank == nil ||
		!trustedRetrieval(items[0], now) || items[0].RequirementKeys[0] != "fees" {
		t.Fatalf("retrieval adapter lost governance fields: %#v", items)
	}
}

func TestFromToolIdentityContract(t *testing.T) {
	now := time.Now().UTC()
	resource, err := FromTool(ToolEvidenceInput{ToolName: "calendar", ResourceID: "event-42", Content: "deadline", ObservedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := FromTool(ToolEvidenceInput{ToolName: "calendar", ResourceID: "event-42", Content: "deadline", ObservedAt: now})
	if resource.ID != again.ID {
		t.Fatal("stable resource must retain evidence identity")
	}
	run, err := FromTool(ToolEvidenceInput{ToolName: "lookup", ToolRunID: "run-1", ResultItemID: "item-1", Content: "result"})
	if err != nil || run.ID == resource.ID {
		t.Fatalf("run-scoped tool evidence identity failed: %#v, %v", run, err)
	}
	if _, err := FromTool(ToolEvidenceInput{ToolName: "lookup", Content: "result"}); err == nil {
		t.Fatal("tool evidence without resource or run/item identity must be rejected")
	}
}
