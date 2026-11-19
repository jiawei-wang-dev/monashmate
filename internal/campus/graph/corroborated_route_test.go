package campusgraph

import (
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"testing"
)

func TestCorroboratedCrossDepartmentRouteRequiresExactAgreement(t *testing.T) {
	q := "How do I order an academic transcript and request a refund for overpaid course fees?"
	intent := IntentResult{Type: IntentMultiDepartmentQuery, Decision: DecisionProceed, Confidence: .9, Entities: IntentEntities{Departments: []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC}}}
	if p := corroboratedKnowledgeRoute(q, intent); len(p.Departments) != 2 {
		t.Fatal("unnecessary routing model required")
	}
	intent.Entities.Departments = []fact.DepartmentID{fact.DepartmentJWC}
	if p := corroboratedKnowledgeRoute(q, intent); len(p.Departments) != 0 {
		t.Fatal("conflicting routing evidence accepted")
	}
}
