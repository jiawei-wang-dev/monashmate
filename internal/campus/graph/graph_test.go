package campusgraph

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	campuscontext "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/context"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

type intentModelFunc func(context.Context, IntentModelInput) (IntentProposal, error)

func (f intentModelFunc) Recognize(ctx context.Context, input IntentModelInput) (IntentProposal, error) {
	return f(ctx, input)
}

type routeModelFunc func(context.Context, RouteModelInput) (RouteProposal, error)

func (f routeModelFunc) Plan(ctx context.Context, input RouteModelInput) (RouteProposal, error) {
	return f(ctx, input)
}

type synthesisModelFunc func(context.Context, SynthesisInput) (AnswerDraft, error)

func (f synthesisModelFunc) Generate(ctx context.Context, input SynthesisInput) (AnswerDraft, error) {
	return f(ctx, input)
}

type memoryServiceFunc func(context.Context, auth.Principal, memory.Query) ([]memory.Candidate, error)

func (f memoryServiceFunc) Query(ctx context.Context, principal auth.Principal, query memory.Query) ([]memory.Candidate, error) {
	return f(ctx, principal, query)
}

type fanoutFunc func(context.Context, []department.DepartmentTask) (department.FanoutResult, error)

func (f fanoutFunc) Run(ctx context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
	return f(ctx, tasks)
}

type testSessionService struct {
	mu       sync.Mutex
	focus    session.Focus
	loadErr  error
	mergeErr error
	loads    int
	merges   int
}

func (s *testSessionService) Load(_ context.Context, sessionID, userID string) (session.Focus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loads++
	if s.loadErr != nil {
		return session.Focus{}, s.loadErr
	}
	if s.focus.SessionID == "" {
		return session.Focus{}, session.ErrNotFound
	}
	return cloneSessionFocus(s.focus), nil
}

func (s *testSessionService) Merge(_ context.Context, sessionID, userID string, structured, explicit session.Patch) (session.Focus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.merges++
	if s.mergeErr != nil {
		return session.Focus{}, s.mergeErr
	}
	current := s.focus
	if current.SessionID == "" || current.UserID != userID || current.SessionID != sessionID {
		current = session.Empty(sessionID, userID)
	}
	s.focus = session.Merge(current, structured, explicit)
	s.focus.Version++
	return cloneSessionFocus(s.focus), nil
}

func cloneSessionFocus(source session.Focus) session.Focus {
	result := source
	result.Slots = cloneStrings(source.Slots)
	result.CurrentEntities = cloneStrings(source.CurrentEntities)
	result.Metadata = cloneStrings(source.Metadata)
	result.CurrentDepartmentScope = append([]fact.DepartmentID(nil), source.CurrentDepartmentScope...)
	result.ActiveRequirementKeys = append([]string(nil), source.ActiveRequirementKeys...)
	return result
}

func TestRuntimeClarificationSkipsExpensiveNodesAndPersistsSafeFocus(t *testing.T) {
	sessions := &testSessionService{focus: session.Focus{SessionID: "s1", UserID: "u1", CurrentIntent: string(IntentKnowledgeQuery),
		Slots: map[string]string{"semester": "S1"}, LastUpdatedAt: time.Now(), Version: 1}}
	var routeCalls, fanoutCalls, synthesisCalls atomic.Int32
	runtime := newTestRuntime(t,
		intentModelFunc(func(context.Context, IntentModelInput) (IntentProposal, error) {
			return IntentProposal{Type: IntentKnowledgeQuery, RequiredSlots: []string{"program"}, Slots: map[string]string{"semester": "S2"}}, nil
		}),
		routeModelFunc(func(context.Context, RouteModelInput) (RouteProposal, error) {
			routeCalls.Add(1)
			return RouteProposal{}, nil
		}),
		memoryServiceFunc(func(context.Context, auth.Principal, memory.Query) ([]memory.Candidate, error) {
			t.Fatal("memory must not run for clarification")
			return nil, nil
		}),
		fanoutFunc(func(context.Context, []department.DepartmentTask) (department.FanoutResult, error) {
			fanoutCalls.Add(1)
			return department.FanoutResult{}, nil
		}),
		synthesisModelFunc(func(context.Context, SynthesisInput) (AnswerDraft, error) {
			synthesisCalls.Add(1)
			return AnswerDraft{}, nil
		}), sessions, GlobalRetryBudget{MaxSynthesisRetries: 1})
	result, err := runtime.Run(context.Background(), testRequest())
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Outcome != OutcomeClarification || !strings.Contains(result.Answer, "program") {
		t.Fatalf("clarification result = %#v", result)
	}
	if routeCalls.Load() != 0 || fanoutCalls.Load() != 0 || synthesisCalls.Load() != 0 {
		t.Fatalf("expensive calls route/fanout/synthesis = %d/%d/%d", routeCalls.Load(), fanoutCalls.Load(), synthesisCalls.Load())
	}
	if sessions.focus.Slots["semester"] != "S2" || sessions.focus.PendingClarification == "" {
		t.Fatalf("saved focus = %#v", sessions.focus)
	}
	if sessions.focus.Metadata["role"] != "" || sessions.focus.Metadata["system_admin"] != "" {
		t.Fatal("authorization data was persisted into session metadata")
	}
}

func TestRuntimeSingleDepartmentPassAndDeterministicCitationMapping(t *testing.T) {
	runtime := newHappyRuntime(t, nil, nil)
	result, err := runtime.Run(context.Background(), testRequest())
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Outcome != OutcomeAnswered || !result.Verification.Passed || len(result.Citations) != 1 {
		t.Fatalf("result = %#v", result)
	}
	if result.Citations[0].DisplayID != "E1" || !strings.Contains(result.Answer, "[E1]") {
		t.Fatalf("citation mapping/result answer = %#v / %q", result.Citations, result.Answer)
	}
	if result.Route == nil || len(result.Route.DepartmentIDs) != 1 || result.RetrievedCount != 1 {
		t.Fatalf("route/retrieved = %#v/%d", result.Route, result.RetrievedCount)
	}
}

func TestRuntimeMemoryAndDepartmentFanoutRunInParallel(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	memoryNode := memoryServiceFunc(func(context.Context, auth.Principal, memory.Query) ([]memory.Candidate, error) {
		started <- "memory"
		<-release
		return nil, nil
	})
	fanout := fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
		started <- "fanout"
		<-release
		return successfulFanout(tasks), nil
	})
	runtime := newHappyRuntime(t, memoryNode, fanout)
	done := make(chan error, 1)
	go func() {
		_, err := runtime.Run(context.Background(), testRequest())
		done <- err
	}()
	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case node := <-started:
			seen[node] = true
		case <-time.After(time.Second):
			t.Fatalf("parallel nodes did not both start: %v", seen)
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
}

func TestRuntimePartialDepartmentFailureProducesLimitedResponse(t *testing.T) {
	route := routeModelFunc(func(context.Context, RouteModelInput) (RouteProposal, error) {
		return RouteProposal{Departments: []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC}, Confidence: .9,
			Requirements: []evidence.CoverageRequirement{
				{Key: "eligibility", Required: true, DepartmentID: fact.DepartmentJWC},
				{Key: "refund", Required: true, DepartmentID: fact.DepartmentCWC},
			}}, nil
	})
	fanout := fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
		var academic, finance department.DepartmentTask
		for _, task := range tasks {
			if task.DepartmentID == fact.DepartmentJWC {
				academic = task
			} else if task.DepartmentID == fact.DepartmentCWC {
				finance = task
			}
		}
		result := successfulFanout([]department.DepartmentTask{academic})
		result.Status = department.FanoutPartial
		result.Results = append(result.Results, department.DepartmentResult{DepartmentID: fact.DepartmentCWC,
			TaskID: finance.TaskID, Status: department.StatusTimeout, StopReason: department.StopTimeout})
		return result, nil
	})
	synth := synthesisModelFunc(func(_ context.Context, input SynthesisInput) (AnswerDraft, error) {
		id := input.Context.Coverage.EvidenceByRequirement["eligibility"][0]
		return AnswerDraft{Claims: []Claim{{ClaimID: "eligibility", Type: ClaimFactual, Text: "可以确认退课资格。",
			EvidenceIDs: []evidence.EvidenceID{id}, RequirementKeys: []string{"eligibility"}}},
			UsedEvidenceIDs: []evidence.EvidenceID{id}, MissingRequirements: []string{"refund"}, Confidence: .7}, nil
	})
	runtime := newTestRuntime(t, defaultIntent(), route, nil, fanout, synth, &testSessionService{}, GlobalRetryBudget{MaxSynthesisRetries: 1})
	request := testRequest()
	request.Principal.DepartmentScope = auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC})
	result, err := runtime.Run(context.Background(), request)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Outcome != OutcomeLimited || !strings.Contains(result.Answer, "refund") || strings.Contains(result.Answer, "退费金额") {
		t.Fatalf("limited result = %#v", result)
	}
	if !result.Trace.Degraded.DepartmentPartial {
		t.Fatal("partial fanout was not traced as degraded")
	}
}

func TestRuntimeMemoryFailureIsDegradedNotFatal(t *testing.T) {
	memoryFailure := memoryServiceFunc(func(context.Context, auth.Principal, memory.Query) ([]memory.Candidate, error) {
		return nil, memory.ErrUnavailable
	})
	runtime := newHappyRuntime(t, memoryFailure, nil)
	result, err := runtime.Run(context.Background(), testRequest())
	if err != nil || result.Outcome != OutcomeAnswered {
		t.Fatalf("result/error = %#v / %v", result, err)
	}
	if !result.Trace.Degraded.MemoryUnavailable {
		t.Fatal("memory degradation was not recorded")
	}
}

func TestRuntimeRetriesSynthesisOnlyAndBoundsAttempts(t *testing.T) {
	var calls atomic.Int32
	synth := synthesisModelFunc(func(_ context.Context, input SynthesisInput) (AnswerDraft, error) {
		attempt := calls.Add(1)
		id := input.AllowedEvidenceIDs[0]
		if attempt == 1 {
			id = "EV-fake"
		}
		return AnswerDraft{Claims: []Claim{{ClaimID: "answer", Type: ClaimFactual, Text: "已验证答案。",
			EvidenceIDs: []evidence.EvidenceID{id}, RequirementKeys: []string{"answer"}}},
			UsedEvidenceIDs: []evidence.EvidenceID{id}, Confidence: .9}, nil
	})
	runtime := newHappyRuntime(t, nil, nil, synth)
	result, err := runtime.Run(context.Background(), testRequest())
	if err != nil || result.Outcome != OutcomeAnswered || calls.Load() != 2 || result.Trace.Retry.SynthesisRetries != 1 {
		t.Fatalf("result/error/calls = %#v / %v / %d", result, err, calls.Load())
	}

	calls.Store(0)
	alwaysFake := synthesisModelFunc(func(_ context.Context, input SynthesisInput) (AnswerDraft, error) {
		calls.Add(1)
		return AnswerDraft{Claims: []Claim{{ClaimID: "answer", Type: ClaimFactual, Text: "bad",
			EvidenceIDs: []evidence.EvidenceID{"EV-fake"}, RequirementKeys: []string{"answer"}}},
			UsedEvidenceIDs: []evidence.EvidenceID{"EV-fake"}}, nil
	})
	runtime = newHappyRuntime(t, nil, nil, alwaysFake)
	result, err = runtime.Run(context.Background(), testRequest())
	if err != nil || result.Outcome != OutcomeHITL || calls.Load() != 2 {
		t.Fatalf("bounded result/error/calls = %#v / %v / %d", result, err, calls.Load())
	}
}

func TestRuntimeParentCancellationAndGlobalTimeout(t *testing.T) {
	blocking := fanoutFunc(func(ctx context.Context, _ []department.DepartmentTask) (department.FanoutResult, error) {
		<-ctx.Done()
		return department.FanoutResult{}, ctx.Err()
	})
	runtime := newHappyRuntimeWithConfig(t, nil, blocking, defaultSynthesis(), 50*time.Millisecond)
	_, err := runtime.Run(context.Background(), testRequest())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("global timeout error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = runtime.Run(ctx, testRequest())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("parent cancellation error = %v", err)
	}
}

func TestIntentMergePriorityAndInvalidModelOutput(t *testing.T) {
	policy := normalizeIntentConfidencePolicy(IntentConfidencePolicy{})
	focus := session.Focus{CurrentIntent: string(IntentKnowledgeQuery), Slots: map[string]string{"semester": "S1", "program": "old"}}
	structured := StructuredInput{IntentType: IntentMultiDepartmentQuery, Slots: map[string]string{"semester": "S2"}}
	merged := mergeIntent(IntentProposal{Type: IntentClarificationResponse, Slots: map[string]string{"semester": "S3"},
		Confidence: .9}, structured, focus, true, policy)
	if merged.Slots["semester"] != "S3" || merged.Slots["program"] != "old" || merged.Type != IntentClarificationResponse {
		t.Fatalf("merged intent = %#v", merged)
	}
	merged = mergeIntent(IntentProposal{Type: "invalid", Confidence: .9}, structured, focus, true, policy)
	if merged.Type != IntentMultiDepartmentQuery || merged.Slots["semester"] != "S2" {
		t.Fatalf("structured/session precedence = %#v", merged)
	}
}

func TestIntentConfidencePolicyDecisions(t *testing.T) {
	defaultPolicy := normalizeIntentConfidencePolicy(IntentConfidencePolicy{})
	if defaultPolicy.High != .75 || defaultPolicy.Medium != .50 {
		t.Fatalf("default policy = %#v", defaultPolicy)
	}
	tests := []struct {
		name       string
		confidence float64
		policy     IntentConfidencePolicy
		want       IntentDecision
	}{
		{name: "high confidence proceeds", confidence: .90, policy: defaultPolicy, want: DecisionProceed},
		{name: "medium confidence proceeds", confidence: .60, policy: defaultPolicy, want: DecisionProceed},
		{name: "default medium boundary proceeds", confidence: .50, policy: defaultPolicy, want: DecisionProceed},
		{name: "below default medium clarifies", confidence: .49, policy: defaultPolicy, want: DecisionClarify},
		{name: "custom medium boundary proceeds", confidence: .70,
			policy: IntentConfidencePolicy{High: .85, Medium: .70}, want: DecisionProceed},
		{name: "below custom medium clarifies", confidence: .69,
			policy: IntentConfidencePolicy{High: .85, Medium: .70}, want: DecisionClarify},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := mergeIntent(IntentProposal{Type: IntentKnowledgeQuery, Confidence: test.confidence},
				StructuredInput{}, session.Focus{}, false, test.policy)
			if result.Decision != test.want {
				t.Fatalf("decision = %q, want %q; result=%#v", result.Decision, test.want, result)
			}
		})
	}
}

func TestRouteTemplateCannotBeWeakenedAndScopeIsEnforced(t *testing.T) {
	registry, _ := department.DefaultConfigRegistry()
	runtime := &Runtime{configs: registry}
	state := CampusGraphState{RequestID: "r", RawQuery: "withdraw and refund", AsOf: time.Now(),
		Intent: IntentResult{Action: "withdrawal_refund"}, Slots: map[string]string{},
		Principal: auth.Principal{UserID: "u", Role: auth.RoleDepartmentAdmin,
			DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC})}}
	requirements := mergeRequirementTemplate(state.Intent, []evidence.CoverageRequirement{
		{Key: "withdraw_eligibility", Required: false, DepartmentID: fact.DepartmentCWC},
		{Key: "extra", Required: false, DepartmentID: fact.DepartmentJWC},
	})
	if !requirements[0].Required || requirements[0].DepartmentID != fact.DepartmentJWC {
		t.Fatalf("fixed template was weakened: %#v", requirements[0])
	}
	route, tasks, _ := runtime.validateAndBuildRoute(state, RouteProposal{Departments: []fact.DepartmentID{
		fact.DepartmentJWC, fact.DepartmentCWC, "dept_unknown"}}, requirements)
	if len(tasks) != 1 || tasks[0].DepartmentID != fact.DepartmentJWC || len(route.Rejected) != 2 {
		t.Fatalf("route/tasks = %#v / %#v", route, tasks)
	}
}

func TestRequestedDepartmentSeedsRouteWithoutBypassingScope(t *testing.T) {
	registry, _ := department.DefaultConfigRegistry()
	runtime := &Runtime{configs: registry}
	state := CampusGraphState{RequestID: "requested-route", RawQuery: "开题报告字数要求", AsOf: time.Now(),
		StructuredInput: StructuredInput{RequestedDepartments: []fact.DepartmentID{fact.DepartmentZFXY}},
		Intent:          IntentResult{Type: IntentKnowledgeQuery}, Slots: map[string]string{},
		Principal: auth.Principal{UserID: "u", Role: auth.RoleDepartmentAdmin,
			DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY})}}
	requirements := ensureRequestedDepartmentRequirements(nil, state.StructuredInput.RequestedDepartments)
	route, tasks, _ := runtime.validateAndBuildRoute(state, RouteProposal{}, requirements)
	if len(requirements) != 1 || !requirements[0].Required ||
		requirements[0].DepartmentID != fact.DepartmentZFXY ||
		len(route.DepartmentIDs) != 1 || route.DepartmentIDs[0] != fact.DepartmentZFXY ||
		len(tasks) != 1 || tasks[0].DepartmentID != fact.DepartmentZFXY {
		t.Fatalf("requirements=%#v route=%#v tasks=%#v", requirements, route, tasks)
	}

	state.Principal.DepartmentScope = auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentHQAQ})
	route, tasks, _ = runtime.validateAndBuildRoute(state, RouteProposal{}, requirements)
	if len(tasks) != 0 || len(route.Rejected) != 1 ||
		route.Rejected[0].DepartmentID != fact.DepartmentZFXY ||
		route.Rejected[0].Reason != "principal_scope_denied" {
		t.Fatalf("out-of-scope route=%#v tasks=%#v", route, tasks)
	}
}

func TestRuntimeExplicitDepartmentSkipsRouteModelWithoutBypassingAuthorization(t *testing.T) {
	routeCalls := 0
	runtime := newTestRuntime(t, defaultIntent(),
		routeModelFunc(func(context.Context, RouteModelInput) (RouteProposal, error) {
			routeCalls++
			return RouteProposal{}, errors.New("route model must not run for an explicit department")
		}), nil,
		fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
			return successfulFanout(tasks), nil
		}), DeterministicModels{}, &testSessionService{}, GlobalRetryBudget{MaxSynthesisRetries: 1})

	request := testRequest()
	request.RawQuery = "双学位硕士研究生的开题报告字数要求是多少？"
	request.StructuredInput.RequestedDepartments = []fact.DepartmentID{fact.DepartmentZFXY}
	request.Principal.DepartmentScope = auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY})
	result, err := runtime.Run(context.Background(), request)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if routeCalls != 0 || result.Outcome != OutcomeAnswered || result.Route == nil ||
		len(result.Route.DepartmentIDs) != 1 || result.Route.DepartmentIDs[0] != fact.DepartmentZFXY ||
		result.Route.MatchedBy != "explicit_route_with_policy_validation" {
		t.Fatalf("routeCalls=%d result=%#v", routeCalls, result)
	}

	request.RequestID = "request-explicit-denied"
	request.Principal.DepartmentScope = auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentHQAQ})
	denied, err := runtime.Run(context.Background(), request)
	if err != nil {
		t.Fatalf("Run(denied) error = %v", err)
	}
	if routeCalls != 0 || denied.Outcome != OutcomeFallback || denied.Route == nil ||
		len(denied.Route.DepartmentIDs) != 0 || len(denied.Route.Rejected) != 1 ||
		denied.Route.Rejected[0].Reason != "principal_scope_denied" {
		t.Fatalf("routeCalls=%d denied=%#v", routeCalls, denied)
	}
}

func TestAggregateEvidenceRecomputesGlobalCoverageAndRejectsWrongScope(t *testing.T) {
	valid := governed("EV-good", fact.DepartmentJWC, []string{"a"}, true)
	nonCitable := governed("EV-low", fact.DepartmentJWC, []string{"b"}, false)
	wrong := governed("EV-wrong", fact.DepartmentCWC, []string{"b"}, true)
	report, rejected := aggregateEvidence([]department.DepartmentResult{{Evidence: []evidence.GovernedEvidence{valid, nonCitable, wrong}}},
		[]evidence.CoverageRequirement{{Key: "a", Required: true, DepartmentID: fact.DepartmentJWC},
			{Key: "b", Required: true, DepartmentID: fact.DepartmentJWC}}, []fact.DepartmentID{fact.DepartmentJWC})
	if report.Coverage.Complete || len(report.Coverage.Missing) != 1 || report.Coverage.Missing[0] != "b" || len(rejected) != 1 {
		t.Fatalf("report/rejected = %#v / %#v", report.Coverage, rejected)
	}
}

func newHappyRuntime(t *testing.T, memoryService MemoryService, fanout DepartmentFanout, synthOverride ...SynthesisModel) *Runtime {
	t.Helper()
	if fanout == nil {
		fanout = fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
			return successfulFanout(tasks), nil
		})
	}
	synth := SynthesisModel(defaultSynthesis())
	if len(synthOverride) > 0 {
		synth = synthOverride[0]
	}
	return newTestRuntime(t, defaultIntent(), defaultRoute(), memoryService, fanout, synth,
		&testSessionService{}, GlobalRetryBudget{MaxSynthesisRetries: 1})
}

func newHappyRuntimeWithConfig(t *testing.T, memoryService MemoryService, fanout DepartmentFanout,
	synth SynthesisModel, timeout time.Duration) *Runtime {
	t.Helper()
	assembler, _ := campuscontext.NewAssembler(campuscontext.Config{MaxCharacters: 20000, SingleItemMaxRunes: 4000})
	registry, _ := department.DefaultConfigRegistry()
	runtime, err := NewRuntime(context.Background(), defaultIntent(), defaultRoute(), synth, nil,
		&testSessionService{}, memoryService, fanout, assembler, registry, nil,
		Config{Timeout: timeout, RetryBudget: GlobalRetryBudget{MaxSynthesisRetries: 1},
			VerificationPolicy: VerificationPolicy{HITLOnConflict: true, HITLOnHighRiskMissing: true, HITLOnSemanticUncertain: true},
			MemoryLimits:       memory.Query{EpisodicLimit: 3, UserLimit: 3, OrganizationLimit: 3}})
	if err != nil {
		t.Fatalf("NewRuntime() error = %v", err)
	}
	return runtime
}

func newTestRuntime(t *testing.T, intent IntentModel, route RouteModel, memoryService MemoryService,
	fanout DepartmentFanout, synth SynthesisModel, sessions SessionService, budget GlobalRetryBudget) *Runtime {
	t.Helper()
	assembler, err := campuscontext.NewAssembler(campuscontext.Config{MaxCharacters: 20000, SingleItemMaxRunes: 4000})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := department.DefaultConfigRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if memoryService == nil {
		memoryService = memoryServiceFunc(func(context.Context, auth.Principal, memory.Query) ([]memory.Candidate, error) { return nil, nil })
	}
	runtime, err := NewRuntime(context.Background(), intent, route, synth, nil, sessions, memoryService, fanout,
		assembler, registry, nil, Config{Timeout: 2 * time.Second, RetryBudget: budget,
			VerificationPolicy: VerificationPolicy{HITLOnConflict: true, HITLOnHighRiskMissing: true, HITLOnSemanticUncertain: true},
			MemoryLimits:       memory.Query{EpisodicLimit: 3, UserLimit: 3, OrganizationLimit: 3}})
	if err != nil {
		t.Fatalf("NewRuntime() error = %v", err)
	}
	return runtime
}

func defaultIntent() IntentModel {
	return intentModelFunc(func(context.Context, IntentModelInput) (IntentProposal, error) {
		return IntentProposal{Type: IntentKnowledgeQuery, Confidence: .9}, nil
	})
}

func defaultRoute() RouteModel {
	return routeModelFunc(func(context.Context, RouteModelInput) (RouteProposal, error) {
		return RouteProposal{Departments: []fact.DepartmentID{fact.DepartmentJWC}, Confidence: .9,
			Requirements: []evidence.CoverageRequirement{{Key: "answer", Description: "answer", Required: true,
				DepartmentID: fact.DepartmentJWC}}}, nil
	})
}

func defaultSynthesis() SynthesisModel {
	return synthesisModelFunc(func(_ context.Context, input SynthesisInput) (AnswerDraft, error) {
		id := input.AllowedEvidenceIDs[0]
		return AnswerDraft{Claims: []Claim{{ClaimID: "answer", Type: ClaimFactual, Text: "这是已验证的校园政策。",
			EvidenceIDs: []evidence.EvidenceID{id}, RequirementKeys: []string{"answer"}}},
			UsedEvidenceIDs: []evidence.EvidenceID{id}, Confidence: .9}, nil
	})
}

func successfulFanout(tasks []department.DepartmentTask) department.FanoutResult {
	results := make([]department.DepartmentResult, 0, len(tasks))
	for _, task := range tasks {
		item := governed(evidence.EvidenceID("EV-"+string(task.DepartmentID)), task.DepartmentID, task.RequirementKeys, true)
		coverage := evidence.BuildCoverage(requirementsForTask(task), []evidence.GovernedEvidence{item})
		results = append(results, department.DepartmentResult{DepartmentID: task.DepartmentID, TaskID: task.TaskID,
			Status: department.StatusSuccess, Evidence: []evidence.GovernedEvidence{item},
			CitationAllowlist: evidence.CitationAllowlist{item.ID: item}, RequirementCoverage: coverage,
			StopReason: department.StopCoverageSatisfied})
	}
	return department.FanoutResult{Status: department.FanoutSuccess, Results: results}
}

func requirementsForTask(task department.DepartmentTask) []evidence.CoverageRequirement {
	result := make([]evidence.CoverageRequirement, 0, len(task.RequirementKeys))
	for _, key := range task.RequirementKeys {
		result = append(result, evidence.CoverageRequirement{Key: key, Required: true, DepartmentID: task.DepartmentID})
	}
	return result
}

func governed(id evidence.EvidenceID, departmentID fact.DepartmentID, keys []string, citable bool) evidence.GovernedEvidence {
	return evidence.GovernedEvidence{RawEvidence: evidence.RawEvidence{ID: id, SourceType: evidence.SourceRetrieval,
		SourceID: "chunk-1", DocumentID: "doc-1", VersionID: "ver-1", ChunkID: "chunk-1",
		DepartmentID: departmentID, Title: "Policy", Content: "Authoritative campus policy content.",
		RequirementKeys: append([]string(nil), keys...), Metadata: map[string]any{"chunk_index": 2}},
		Citable: citable, Level: evidence.EvidenceLevelHigh, Score: evidence.EvidenceScore{Final: .9}}
}

func testRequest() Request {
	return Request{RequestID: "request-1", SessionID: "session-1", RawQuery: "教务政策是什么？", AsOf: time.Now().UTC(),
		Principal: auth.Principal{UserID: "u1", Role: auth.RoleDepartmentAdmin,
			DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC})}}
}
