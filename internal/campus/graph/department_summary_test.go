package campusgraph

import (
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestGlobalSummaryHintsRequireGovernedSourcesInTheSameDepartment(t *testing.T) {
	item := governed("EV-safe", fact.DepartmentJWC, []string{"answer"}, true)
	allowlist := evidence.CitationAllowlist{item.ID: item}
	result := department.DepartmentResult{DepartmentID: fact.DepartmentJWC, SummaryGenerated: true, Summary: "Department model answer", SummaryEvidenceIDs: []evidence.EvidenceID{item.ID}}
	hints := validatedDepartmentSummaries([]department.DepartmentResult{result}, allowlist)
	if len(hints) != 1 || !hints[0].NonAuthoritative || hints[0].Sources[0].DocumentID != item.DocumentID {
		t.Fatalf("missing validated hint: %+v", hints)
	}
	result.DepartmentID = fact.DepartmentCWC
	if len(validatedDepartmentSummaries([]department.DepartmentResult{result}, allowlist)) != 0 {
		t.Fatal("cross-department summary laundered evidence")
	}
	result.DepartmentID = fact.DepartmentJWC
	result.SummaryEvidenceIDs = []evidence.EvidenceID{"not-allowed"}
	if len(validatedDepartmentSummaries([]department.DepartmentResult{result}, allowlist)) != 0 {
		t.Fatal("untrusted evidence laundered")
	}
	result.SummaryGenerated = false
	if len(validatedDepartmentSummaries([]department.DepartmentResult{result}, allowlist)) != 0 {
		t.Fatal("fallback presented as generated summary")
	}
}
