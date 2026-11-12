package portal

import (
	"slices"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

func TestApprovedClusterCasesFiltersUnsafeAndDuplicateReplays(t *testing.T) {
	valid := learning.ReplayCase{ID: "valid", Query: "question one", Status: learning.ReplayApproved,
		Policy: learning.ReplayCurrentPolicy, Expectations: learning.ReplayExpectations{
			Outcome: campusgraph.OutcomeAnswered, DocumentIDs: []string{"policy"},
			Departments: []fact.DepartmentID{fact.DepartmentJWC},
		}}
	duplicate, draft, other, second := valid, valid, valid, valid
	duplicate.ID = "duplicate"
	draft.ID, draft.Query, draft.Status = "draft", "draft question", learning.ReplayCandidate
	other.ID, other.Query, other.Expectations.Departments = "other", "other question", []fact.DepartmentID{fact.DepartmentCWC}
	second.ID, second.Query = "second", "question two"
	got := approvedClusterCases([]learning.ReplayCase{valid, duplicate, draft, other, second}, string(fact.DepartmentJWC))
	if !slices.Equal(got, []string{"valid", "second"}) {
		t.Fatalf("selected cases = %v", got)
	}
}
