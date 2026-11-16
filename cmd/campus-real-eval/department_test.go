package main

import (
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

func TestDepartmentEvaluationCannotBorrowCorrectGlobalAnswer(t *testing.T) {
	item := learning.ReplayCase{ID: "case", Principal: auth.Principal{DepartmentScope: auth.NewDepartmentScope(true, nil)}, Expectations: learning.ReplayExpectations{Outcome: graph.OutcomeAnswered, RequiredFacts: []string{"digital"}, DocumentTitles: []string{"Transcripts"}}}
	citation := graph.Citation{DocumentTitle: "Transcripts", EvidenceID: "EV-test", DepartmentID: fact.DepartmentJWC, DocumentID: "doc-test"}
	output := graph.CampusFinalResult{Outcome: graph.OutcomeAnswered, Answer: "You can order a digital transcript", Citations: []graph.Citation{citation}, Trace: graph.GlobalTraceData{DepartmentSummaries: []graph.DepartmentSummary{{Summary: "Wrong answer", Sources: []graph.Citation{citation}}}}}
	if evaluateDepartmentAnswers(item, output, 0).Passed {
		t.Fatal("global answer masked incorrect department model")
	}
	output.Trace.DepartmentSummaries[0].Summary = "Order a digital transcript"
	if result := evaluateDepartmentAnswers(item, output, 0); !result.Passed {
		t.Fatalf("valid department answer rejected: %+v", result)
	}
	if output.Answer != "You can order a digital transcript" {
		t.Fatal("actual graph answer mutated")
	}
	output.Trace.DepartmentSummaries = nil
	if evaluateDepartmentAnswers(item, output, 0).Passed {
		t.Fatal("missing department generation accepted")
	}
}
