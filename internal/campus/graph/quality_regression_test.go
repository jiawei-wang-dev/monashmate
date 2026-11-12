package campusgraph

import (
	"context"
	"testing"

	campuscontext "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/context"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestDeterministicSynthesisUsesRankedContext(t *testing.T) {
	draft, err := (DeterministicModels{}).Generate(context.Background(), SynthesisInput{
		Requirements: []evidence.CoverageRequirement{{Key: "answer"}},
		Context: campuscontext.Bundle{
			Evidence: []campuscontext.Item{
				{ID: "unrelated", Content: "Out of scope for this requirement"},
				{ID: "z-ranked-first", Content: "The relevant source"},
				{ID: "a-ranked-last", Content: "The less relevant source"},
			},
			Coverage: evidence.CoverageReport{EvidenceByRequirement: map[string][]evidence.EvidenceID{
				"answer": {"a-ranked-last", "z-ranked-first"},
			}},
		},
	})
	if err != nil || len(draft.Claims) != 1 || draft.AnswerText != "The relevant source" {
		t.Fatalf("unexpected ranked synthesis: %#v, %v", draft, err)
	}
}

func TestCorroboratedRouteRequiresAgreement(t *testing.T) {
	query := "How do I order an academic transcript?"
	intent := IntentResult{Type: IntentKnowledgeQuery, Decision: DecisionProceed, Confidence: .9,
		Entities: IntentEntities{Departments: []fact.DepartmentID{fact.DepartmentJWC}}}
	if got := corroboratedKnowledgeRoute(query, intent); len(got.Departments) != 1 || len(got.Requirements) != 1 {
		t.Fatalf("corroborated route missing scope or requirements: %#v", got)
	}
	intent.Entities.Departments = []fact.DepartmentID{fact.DepartmentCWC}
	if got := corroboratedKnowledgeRoute(query, intent); len(got.Departments) != 0 {
		t.Fatalf("conflicting route used the fast path: %#v", got)
	}
}
