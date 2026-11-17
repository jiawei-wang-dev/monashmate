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

func TestUnresolvedReferenceClarifiesWithoutInventingAnAntecedent(t *testing.T) {
	req := testRequest()
	req.RawQuery = "Could you explain what I need to do about that?"
	proposal := clarifyUnresolvedReference(req, session.Empty(req.SessionID, req.Principal.UserID), false, IntentProposal{Type: IntentFallback, Confidence: .8})
	intent := mergeIntent(proposal, req.StructuredInput, session.Focus{}, false, normalizeIntentConfidencePolicy(IntentConfidencePolicy{}))
	if intent.Decision != DecisionClarify || proposal.Confidence != .8 || len(intent.MissingSlots) != 1 || intent.MissingSlots[0] != "topic" {
		t.Fatalf("unresolved referent guessed or confidence weakened: %+v", intent)
	}
	req.RawQuery = "Tell me a joke"
	if got := clarifyUnresolvedReference(req, session.Focus{}, false, IntentProposal{Type: IntentFallback}); got.Type != IntentFallback {
		t.Fatal("out-of-scope fallback changed")
	}
}

func TestDepartmentAloneCannotResolveAConversationalObject(t *testing.T) {
	req := testRequest()
	req.RawQuery = "Can I get it digitally?"
	focus := session.Focus{CurrentIntent: string(IntentKnowledgeQuery), CurrentDepartmentScope: []fact.DepartmentID{fact.DepartmentJWC}}
	state := CampusGraphState{RawQuery: req.RawQuery, Principal: req.Principal, RestoredSessionFocus: focus, SessionFocusAvailable: true}
	if contextualFollowUp(state) {
		t.Fatal("a department was mistaken for a document antecedent")
	}
	proposal := clarifyUnresolvedReference(req, focus, true, IntentProposal{Type: IntentKnowledgeQuery, Confidence: .9})
	if intent := mergeIntent(proposal, req.StructuredInput, focus, true, normalizeIntentConfidencePolicy(IntentConfidencePolicy{})); intent.Decision != DecisionClarify {
		t.Fatalf("missing antecedent was guessed: %+v", intent)
	}
}

func TestCitedTopicSurvivesTwoActualGraphTurns(t *testing.T) {
	sessions := &testSessionService{}
	var queries []string
	fanout := fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
		queries = append(queries, tasks[0].Query)
		return successfulFanout(tasks), nil
	})
	runtime := newTestRuntime(t, defaultIntent(), defaultRoute(), nil, fanout, DeterministicModels{}, sessions, GlobalRetryBudget{})
	first := testRequest()
	first.RawQuery = "How can I order an academic transcript?"
	first.StructuredInput.RequestedDepartments = []fact.DepartmentID{fact.DepartmentJWC}
	result, err := runtime.Run(context.Background(), first)
	if err != nil || result.Outcome != OutcomeAnswered || len(result.Citations) == 0 {
		t.Fatalf("first turn: %+v %v", result, err)
	}
	topic := sessions.focus.CurrentEntities["topic"]
	if topic == "" || topic != result.Citations[0].DocumentTitle {
		t.Fatal("citation title was not persisted")
	}
	second := first
	second.RequestID = "second-turn"
	second.RawQuery = "Can I get it digitally?"
	second.StructuredInput.RequestedDepartments = nil
	result, err = runtime.Run(context.Background(), second)
	if err != nil || result.Outcome != OutcomeAnswered || len(queries) != 2 || !strings.Contains(queries[1], topic) {
		t.Fatalf("second turn lost context: %+v %v %v", result, err, queries)
	}
}

func TestResolvedFollowUpCannotBeAResponseToNonexistentClarification(t *testing.T) {
	req := testRequest()
	req.RawQuery = "Can I get it digitally?"
	focus := session.Focus{CurrentIntent: string(IntentKnowledgeQuery), CurrentDepartmentScope: []fact.DepartmentID{fact.DepartmentJWC}, CurrentEntities: map[string]string{"topic": "Academic Transcripts"}}
	proposal := IntentProposal{Type: IntentClarificationResponse, Confidence: .8, RequiredSlots: []string{"topic"}}
	updated := reconcileFollowUpIntent(req, focus, true, proposal)
	if updated.Type != IntentKnowledgeQuery || updated.Confidence != proposal.Confidence || updated.Slots["topic"] != "Academic Transcripts" {
		t.Fatalf("resolved follow-up was not reconciled: %+v", updated)
	}
	focus.PendingClarification = "Which semester?"
	if got := reconcileFollowUpIntent(req, focus, true, proposal); got.Type != IntentClarificationResponse {
		t.Fatal("pending clarification was overridden")
	}
}
