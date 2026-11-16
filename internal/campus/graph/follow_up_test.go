package campusgraph

import (
	"context"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

func TestFollowUpPassesScopedTopicToIntentAndRetrieval(t *testing.T) {
	sessions := &testSessionService{focus: session.Focus{UserID: "u1", SessionID: "session-1", CurrentIntent: string(IntentKnowledgeQuery), CurrentDepartmentScope: []fact.DepartmentID{fact.DepartmentJWC}, CurrentEntities: map[string]string{"topic": "Academic Transcripts"}}}
	var captured IntentModelInput
	var tasks []department.DepartmentTask
	runtime := newTestRuntime(t, intentModelFunc(func(_ context.Context, in IntentModelInput) (IntentProposal, error) {
		captured = in
		return IntentProposal{Type: IntentKnowledgeQuery, Confidence: .9}, nil
	}),
		routeModelFunc(func(context.Context, RouteModelInput) (RouteProposal, error) {
			t.Fatal("single scoped follow-up should not need another routing model call")
			return RouteProposal{}, nil
		}), nil,
		fanoutFunc(func(_ context.Context, in []department.DepartmentTask) (department.FanoutResult, error) {
			tasks = in
			return successfulFanout(in), nil
		}), DeterministicModels{}, sessions, GlobalRetryBudget{})
	req := testRequest()
	req.RawQuery = "Can I get it digitally?"
	out, err := runtime.Run(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if captured.SessionTopic != "Academic Transcripts" || len(captured.SessionDepartments) != 1 {
		t.Fatalf("missing context: %+v", captured)
	}
	if out.Outcome != OutcomeAnswered || len(tasks) != 1 || !strings.Contains(tasks[0].Query, "Academic Transcripts") || !strings.Contains(tasks[0].Query, req.RawQuery) {
		t.Fatalf("lost follow-up: %+v tasks=%+v", out, tasks)
	}
	if req.RawQuery != "Can I get it digitally?" {
		t.Fatal("original question overwritten")
	}
}
func TestFollowUpCannotRestoreRevokedScopeOrOverrideNewTopic(t *testing.T) {
	state := CampusGraphState{RawQuery: "Can I get it digitally?", SessionFocusAvailable: true, Principal: testRequest().Principal,
		RestoredSessionFocus: session.Focus{CurrentIntent: string(IntentKnowledgeQuery), CurrentDepartmentScope: []fact.DepartmentID{fact.DepartmentCWC}}, Intent: IntentResult{Type: IntentKnowledgeQuery, Decision: DecisionProceed, Confidence: .9}}
	if contextualFollowUp(state) || len(followUpRoute(state).Departments) > 0 {
		t.Fatal("revoked scope restored")
	}
	state.RestoredSessionFocus.CurrentDepartmentScope = []fact.DepartmentID{fact.DepartmentJWC}
	state.RawQuery = "Can I get a refund for that?"
	if contextualFollowUp(state) || departmentQuery(state, fact.DepartmentCWC) != state.RawQuery {
		t.Fatal("old topic replaced explicit refund question")
	}
	state.RawQuery = "Can I get it digitally?"
	state.RestoredSessionFocus.CurrentDepartmentScope = append(state.RestoredSessionFocus.CurrentDepartmentScope, fact.DepartmentCWC)
	state.Principal.DepartmentScope = auth.NewDepartmentScope(true, nil)
	if contextualFollowUp(state) {
		t.Fatal("ambiguous previous scope was guessed")
	}
}
func TestSessionTopicContainsOnlyBoundedAuthoritativeCitationTitle(t *testing.T) {
	state := CampusGraphState{RawQuery: "secret user input", Slots: map[string]string{"password": "secret", "program": "Masters"}}
	values := sessionEntities(state, CampusFinalResult{Citations: []Citation{{DocumentTitle: strings.Repeat("学", 250)}}})
	if len([]rune(values["topic"])) != 200 || values["password"] != "" || values["program"] != "Masters" {
		t.Fatalf("unsafe or truncated Unicode context: %+v", values)
	}
	values = sessionEntities(state, CampusFinalResult{Citations: []Citation{{DocumentTitle: "A"}, {DocumentTitle: "B"}}})
	if values["topic"] != "" {
		t.Fatal("ambiguous document topic stored")
	}
}
