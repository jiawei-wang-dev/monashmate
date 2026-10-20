package compat

import (
	"encoding/json"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	campusgraph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

func TestMapCampusChatResultMatchesFrozenPhaseZeroShape(t *testing.T) {
	mapped := MapCampusChatResult(campusgraph.CampusFinalResult{SessionID: "session-example", Answer: "answer",
		Citations: []campusgraph.Citation{{EvidenceID: evidence.EvidenceID("EV-stable"), DocumentID: "doc-example",
			DocumentTitle: "Policy", DepartmentID: fact.DepartmentZFXY, ChunkIndex: 2,
			SectionPath: []string{"section"}, Snippet: "snippet"}},
		DepartmentIDs: []fact.DepartmentID{fact.DepartmentZFXY}, Confidence: .94,
		IntentType: campusgraph.IntentKnowledgeQuery, RetrievedCount: 4,
		Verification: campusgraph.VerificationResult{Passed: true, Score: .96, Issues: []campusgraph.VerificationIssue{}},
		Route: &campusgraph.RouteResult{DepartmentIDs: []fact.DepartmentID{fact.DepartmentZFXY},
			DepartmentNames: []string{"中法学院"}, MatchedBy: "department_router", Confidence: .98,
			Reasons: []string{"matched"}}})
	encoded, err := json.Marshal(mapped)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"session_id", "answer", "citations", "dept_ids", "confidence", "intent_type",
		"verification", "retrieved_count", "route"} {
		if _, ok := object[field]; !ok {
			t.Errorf("mapped ChatResult missing %q", field)
		}
	}
	citations := object["citations"].([]any)
	citation := citations[0].(map[string]any)
	for _, field := range []string{"doc_id", "doc_title", "dept_id", "chunk_index", "section_path", "snippet"} {
		if _, ok := citation[field]; !ok {
			t.Errorf("mapped citation missing %q", field)
		}
	}
	verification := object["verification"].(map[string]any)
	for _, field := range []string{"passed", "score", "issues"} {
		if _, ok := verification[field]; !ok {
			t.Errorf("mapped verification missing %q", field)
		}
	}
}

func TestMapCampusChatResultKeepsRouteOptional(t *testing.T) {
	mapped := MapCampusChatResult(campusgraph.CampusFinalResult{SessionID: "s",
		Verification: campusgraph.VerificationResult{Issues: []campusgraph.VerificationIssue{}}})
	encoded, err := json.Marshal(mapped)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil {
		t.Fatal(err)
	}
	if _, exists := object["route"]; exists {
		t.Fatal("nil route must remain optional")
	}
}
