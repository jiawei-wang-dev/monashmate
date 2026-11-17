package main

import (
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

func conversationFixture() (controlledCase, completedCase) {
	item := controlledCase{ReplayCase: learning.ReplayCase{ID: "follow-up", Principal: auth.Principal{UserID: "student", DepartmentScope: auth.NewDepartmentScope(true, nil)}, Expectations: learning.ReplayExpectations{DocumentTitles: []string{"never inject this expected title"}}}, ContextFromCaseID: "first"}
	previous := completedCase{passed: true, userID: "student", output: graph.CampusFinalResult{Outcome: graph.OutcomeAnswered, IntentType: graph.IntentKnowledgeQuery, DepartmentIDs: []fact.DepartmentID{fact.DepartmentJWC}, Verification: graph.VerificationResult{Passed: true}, Citations: []graph.Citation{{EvidenceID: "EV-real", DocumentID: "doc-real", DocumentTitle: "Actual source title", DepartmentID: fact.DepartmentJWC}}}}
	return item, previous
}

func TestConversationUsesOnlyActualVerifiedFirstTurnSources(t *testing.T) {
	item, previous := conversationFixture()
	prepared, err := prepareConversationCase(item, map[string]completedCase{"first": previous})
	if err != nil || prepared.SessionFocus == nil || prepared.SessionFocus.CurrentEntities["topic"] != "Actual source title" {
		t.Fatalf("context not derived from real result: %+v %v", prepared, err)
	}
	if item.SessionFocus != nil || prepared.Expectations.DocumentTitles[0] != "never inject this expected title" {
		t.Fatal("fixture or expected result was changed")
	}
}

func TestConversationCannotInventContextForFailedAmbiguousOrUnauthorizedTurns(t *testing.T) {
	for _, mode := range []string{"missing", "failed", "unverified", "no citation", "ambiguous", "wrong owner", "revoked scope", "fallback"} {
		t.Run(mode, func(t *testing.T) {
			item, previous := conversationFixture()
			completed := map[string]completedCase{}
			switch mode {
			case "failed":
				previous.passed = false
			case "unverified":
				previous.output.Verification.Passed = false
			case "no citation":
				previous.output.Citations = nil
			case "ambiguous":
				previous.output.Citations = append(previous.output.Citations, graph.Citation{EvidenceID: "EV-other", DocumentID: "other", DocumentTitle: "Different subject", DepartmentID: fact.DepartmentJWC})
			case "wrong owner":
				previous.userID = "another user"
			case "revoked scope":
				item.Principal.DepartmentScope = auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentCWC})
			case "fallback":
				previous.output.Outcome = graph.OutcomeLimited
			}
			if mode != "missing" {
				completed["first"] = previous
			}
			if _, err := prepareConversationCase(item, completed); err == nil {
				t.Fatal("unsafe context accepted")
			}
		})
	}
}
