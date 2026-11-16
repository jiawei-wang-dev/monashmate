package campusgraph

import (
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestDepartmentQueriesRetainEachExplicitBusinessClause(t *testing.T) {
	query := "How do I order an academic transcript and request a refund for overpaid course fees?"
	state := CampusGraphState{RawQuery: query}
	ids := []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC}
	academic := scopedDepartmentQuery(state, ids, fact.DepartmentJWC)
	finance := scopedDepartmentQuery(state, ids, fact.DepartmentCWC)
	if academic != "How do I order an academic transcript" || finance != "request a refund for overpaid course fees?" {
		t.Fatalf("lost clauses: %q / %q", academic, finance)
	}
	proposal := enrichIntentProposal(query, IntentProposal{Type: IntentKnowledgeQuery, Confidence: .9})
	if proposal.Type != IntentMultiDepartmentQuery {
		t.Fatalf("English multi-topic intent lost: %+v", proposal)
	}
	if state.RawQuery != query {
		t.Fatal("original question mutated")
	}
}
func TestDepartmentQueryPreservesAmbiguousContextAndScope(t *testing.T) {
	ids := []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC}
	for _, query := range []string{"Can I get an academic transcript and that refund? Terms depend on my visa.", "academic transcript and library borrowing", "Anderson academic transcript refund policy"} {
		if actual := scopedDepartmentQuery(CampusGraphState{RawQuery: query}, ids, fact.DepartmentCWC); actual != query {
			t.Fatalf("ambiguous/unauthorized clause rewritten: %q", actual)
		}
	}
	if explicitlyRequestsMultipleDepartments("Anderson academic transcript refund policy", ids) {
		t.Fatal("substring and became a conjunction")
	}
	state := CampusGraphState{RawQuery: "教务处选课以及财务处退费"}
	if q := scopedDepartmentQuery(state, ids, fact.DepartmentCWC); q != "财务处退费" || strings.Contains(q, "选课") {
		t.Fatalf("Chinese clause lost: %q", q)
	}
}
