package campusgraph

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

func TestDeterministicIntentRecognizesCampusDomainsAndEntities(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		domain     string
		department fact.DepartmentID
		date       string
		keyword    string
	}{
		{name: "administrative notice", query: "教务处本周选课通知在哪里？", domain: "administrative_notice",
			department: fact.DepartmentJWC, date: "本周", keyword: "选课"},
		{name: "administrative procedure", query: "财务处退费如何办理手续？", domain: "administrative_procedure",
			department: fact.DepartmentCWC, keyword: "退费"},
		{name: "campus document", query: "请查询中法学院开题答辩规定", domain: "campus_document",
			department: fact.DepartmentZFXY, keyword: "开题答辩"},
		{name: "department consultation", query: "后勤宿舍行李寄存有什么要求？", domain: "department_service",
			department: fact.DepartmentHQAQ, keyword: "宿舍"},
	}
	models := DeterministicModels{}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			proposal, err := models.Recognize(context.Background(), IntentModelInput{Query: test.query})
			if err != nil {
				t.Fatalf("Recognize() error = %v", err)
			}
			if proposal.Type != IntentKnowledgeQuery || proposal.Domain != test.domain || proposal.Confidence < .75 {
				t.Fatalf("proposal = %#v", proposal)
			}
			if !containsDepartment(proposal.Entities.Departments, test.department) {
				t.Fatalf("departments = %#v", proposal.Entities.Departments)
			}
			if test.date != "" && proposal.Entities.Date != test.date {
				t.Fatalf("date = %q, want %q", proposal.Entities.Date, test.date)
			}
			if !containsString(proposal.Entities.Keywords, test.keyword) {
				t.Fatalf("keywords = %#v", proposal.Entities.Keywords)
			}
		})
	}
}

func TestDeterministicIntentRecognizesMultipleDepartments(t *testing.T) {
	proposal, err := (DeterministicModels{}).Recognize(context.Background(), IntentModelInput{
		Query: "教务处退课以及财务处退费分别有什么规定？",
	})
	if err != nil {
		t.Fatalf("Recognize() error = %v", err)
	}
	if proposal.Type != IntentMultiDepartmentQuery ||
		!containsDepartment(proposal.Entities.Departments, fact.DepartmentJWC) ||
		!containsDepartment(proposal.Entities.Departments, fact.DepartmentCWC) {
		t.Fatalf("proposal = %#v", proposal)
	}
}

func TestIntentPolicyGuardUsesExplicitMultiDepartmentSemantics(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		proposal IntentProposal
		want     IntentType
	}{
		{name: "proposal word count", query: "双学位硕士研究生的开题报告字数是多少？",
			proposal: IntentProposal{Type: IntentMultiDepartmentQuery, Confidence: .9}, want: IntentKnowledgeQuery},
		{name: "graduate requirements", query: "学校研究生毕业条件是什么？",
			proposal: IntentProposal{Type: IntentFallback, Confidence: .8}, want: IntentKnowledgeQuery},
		{name: "scholarship", query: "如何申请学校奖学金？",
			proposal: IntentProposal{Type: IntentFallback, Confidence: .8}, want: IntentKnowledgeQuery},
		{name: "leave process", query: "校园请假流程是什么？",
			proposal: IntentProposal{Type: IntentFallback, Confidence: .8}, want: IntentKnowledgeQuery},
		{name: "responsible department", query: "哪个部门负责研究生开题报告管理？",
			proposal: IntentProposal{Type: IntentMultiDepartmentQuery, Confidence: .9}, want: IntentKnowledgeQuery},
		{name: "two departments separately", query: "教务处和研究生院分别负责什么？",
			proposal: IntentProposal{Type: IntentKnowledgeQuery, Confidence: .9}, want: IntentMultiDepartmentQuery},
		{name: "compare two policies", query: "学生处和财务处的政策有什么区别？",
			proposal: IntentProposal{Type: IntentKnowledgeQuery, Confidence: .9}, want: IntentMultiDepartmentQuery},
		{name: "casual weather", query: "你好，今天天气怎么样？",
			proposal: IntentProposal{Type: IntentFallback, Confidence: .9}, want: IntentFallback},
		{name: "unintelligible", query: "???",
			proposal: IntentProposal{Type: IntentFallback, Confidence: .1}, want: IntentFallback},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := enrichIntentProposal(test.query, test.proposal)
			if got.Type != test.want {
				t.Fatalf("intent = %q, want %q; proposal=%#v", got.Type, test.want, got)
			}
		})
	}
}

func TestIntentPolicyGuardDistinguishesInferredAndExplicitDepartments(t *testing.T) {
	inferred := enrichIntentProposal("双学位硕士研究生的开题报告字数是多少？", IntentProposal{
		Type: IntentMultiDepartmentQuery, Confidence: .9,
		Entities: IntentEntities{Departments: []fact.DepartmentID{fact.DepartmentYJSY, fact.DepartmentZFXY}},
	})
	if len(inferred.Entities.Departments) < 2 || inferred.Type != IntentKnowledgeQuery {
		t.Fatalf("inferred entities must not force multi-department intent: %#v", inferred)
	}

	explicit := enrichIntentProposal("教务处和研究生院分别负责什么？", IntentProposal{
		Type: IntentKnowledgeQuery, Confidence: .9,
	})
	if explicit.Type != IntentMultiDepartmentQuery || len(explicit.Entities.Departments) < 2 {
		t.Fatalf("explicit multi-department request was lost: %#v", explicit)
	}
}

func TestIntentPolicyGuardRecoversInvalidModelOutputOnlyForStrongCampusQuery(t *testing.T) {
	invalid := IntentProposal{Type: IntentFallback, ReasonCode: "invalid_intent_model_output"}
	recovered := recoverInvalidIntentWithExplicitRoute(
		"防汛响应期间图书馆从什么时候暂停开放？",
		StructuredInput{RequestedDepartments: []fact.DepartmentID{fact.DepartmentHQAQ}}, invalid)
	if recovered.Type != IntentKnowledgeQuery || recovered.Confidence < 0.75 ||
		recovered.ReasonCode != "intent_policy_guard_invalid_model_output" {
		t.Fatalf("strong campus query was not safely recovered: %#v", recovered)
	}

	unrelated := recoverInvalidIntentWithExplicitRoute("给我讲个笑话",
		StructuredInput{RequestedDepartments: []fact.DepartmentID{fact.DepartmentHQAQ}}, invalid)
	if unrelated.Type != IntentFallback || unrelated.ReasonCode != "invalid_intent_model_output" {
		t.Fatalf("unrelated invalid model output must remain fallback: %#v", unrelated)
	}

	withoutExplicitRoute := recoverInvalidIntentWithExplicitRoute(
		"防汛响应期间图书馆从什么时候暂停开放？", StructuredInput{}, invalid)
	if withoutExplicitRoute.Type != IntentFallback {
		t.Fatalf("model failure without an explicit department must remain fallback: %#v", withoutExplicitRoute)
	}
}

func TestIntentProviderFailureUsesSafeFallbackWithoutRouting(t *testing.T) {
	var routeCalled bool
	runtime := newTestRuntime(t,
		intentModelFunc(func(context.Context, IntentModelInput) (IntentProposal, error) {
			return IntentProposal{}, errors.New("provider unavailable")
		}),
		routeModelFunc(func(context.Context, RouteModelInput) (RouteProposal, error) {
			routeCalled = true
			return RouteProposal{}, nil
		}), nil,
		fanoutFunc(func(context.Context, []department.DepartmentTask) (department.FanoutResult, error) {
			t.Fatal("fanout must not run after intent failure")
			return department.FanoutResult{}, nil
		}), defaultSynthesis(), &testSessionService{}, GlobalRetryBudget{MaxSynthesisRetries: 1})
	result, err := runtime.Run(context.Background(), testRequest())
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if routeCalled || result.Outcome != OutcomeFallback || result.IntentType != IntentFallback {
		t.Fatalf("routeCalled=%v result=%#v", routeCalled, result)
	}
}

func TestRouteProviderFailureUsesScopedDeterministicPolicy(t *testing.T) {
	registry, err := department.DefaultConfigRegistry()
	if err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{configs: registry}
	state := CampusGraphState{RequestID: "request", RawQuery: "暴雨天气有哪些安全事项？", AsOf: time.Now().UTC(),
		Intent: IntentResult{Type: IntentKnowledgeQuery, Entities: IntentEntities{Departments: []fact.DepartmentID{fact.DepartmentHQAQ}}},
		Principal: auth.Principal{UserID: "student", Role: auth.RoleStudent,
			DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentHQAQ})}}
	proposal, err := (DeterministicModels{}).Plan(context.Background(), RouteModelInput{Query: state.RawQuery, Intent: state.Intent,
		Departments: fact.FrozenDepartments()})
	if err != nil {
		t.Fatal(err)
	}
	requirements := mergeRequirementTemplate(state.Intent, proposal.Requirements)
	route, tasks, _ := runtime.validateAndBuildRoute(state, proposal, requirements)
	if len(tasks) != 1 || tasks[0].DepartmentID != fact.DepartmentHQAQ || len(route.Rejected) != 0 {
		t.Fatalf("route=%#v tasks=%#v", route, tasks)
	}
	state.Principal.DepartmentScope = auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC})
	route, tasks, _ = runtime.validateAndBuildRoute(state, proposal, requirements)
	if len(tasks) != 0 || len(route.Rejected) != 1 || route.Rejected[0].Reason != "principal_scope_denied" {
		t.Fatalf("out-of-scope route=%#v tasks=%#v", route, tasks)
	}
}

func TestIntentDepartmentEntitiesProduceDeterministicRouteProposal(t *testing.T) {
	intent := IntentResult{Type: IntentKnowledgeQuery,
		Entities: IntentEntities{Departments: []fact.DepartmentID{fact.DepartmentHQAQ}}}
	proposal, err := (DeterministicModels{}).Plan(context.Background(), RouteModelInput{
		Query: "暴雨天气有哪些安全事项？", Intent: intent, Departments: fact.FrozenDepartments()})
	if err != nil {
		t.Fatal(err)
	}
	if len(proposal.Departments) != 1 || proposal.Departments[0] != fact.DepartmentHQAQ || len(proposal.Requirements) != 1 {
		t.Fatalf("proposal=%#v", proposal)
	}
}

func TestIntentRecognitionHonorsContextCancellation(t *testing.T) {
	intentStarted := make(chan struct{})
	runtime := newTestRuntime(t,
		intentModelFunc(func(ctx context.Context, _ IntentModelInput) (IntentProposal, error) {
			close(intentStarted)
			<-ctx.Done()
			return IntentProposal{}, ctx.Err()
		}), defaultRoute(), nil,
		fanoutFunc(func(context.Context, []department.DepartmentTask) (department.FanoutResult, error) {
			return department.FanoutResult{}, nil
		}), defaultSynthesis(), &testSessionService{},
		GlobalRetryBudget{MaxSynthesisRetries: 1})
	ctx, cancel := context.WithCancel(context.Background())
	type runResult struct {
		result CampusFinalResult
		err    error
	}
	done := make(chan runResult, 1)
	go func() {
		result, err := runtime.Run(ctx, testRequest())
		done <- runResult{result: result, err: err}
	}()
	select {
	case <-intentStarted:
		cancel()
	case <-time.After(time.Second):
		t.Fatal("intent model did not start")
	}
	select {
	case completed := <-done:
		if !errors.Is(completed.err, context.Canceled) {
			t.Fatalf("Run() error = %v, want context cancellation", completed.err)
		}
		if completed.result.Outcome != OutcomeFailed || completed.result.SessionID == "" ||
			completed.result.ResponseID == "" || completed.result.Trace.Metadata["error_code"] == "" {
			t.Fatalf("Run() failure result = %#v", completed.result)
		}
	case <-time.After(time.Second):
		t.Fatal("intent cancellation did not stop the graph")
	}
}

func TestIntentDepartmentEntityRoutesWithinPrincipalScope(t *testing.T) {
	registry, err := department.DefaultConfigRegistry()
	if err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{configs: registry}
	proposal, err := (DeterministicModels{}).Recognize(context.Background(), IntentModelInput{Query: "教务处选课规定"})
	if err != nil {
		t.Fatal(err)
	}
	intent := mergeIntent(proposal, StructuredInput{}, session.Focus{}, false,
		normalizeIntentConfidencePolicy(IntentConfidencePolicy{}))
	routeProposal, err := (DeterministicModels{}).Plan(context.Background(), RouteModelInput{
		Query: "教务处选课规定", Intent: intent, Departments: fact.FrozenDepartments(),
	})
	if err != nil {
		t.Fatal(err)
	}
	state := CampusGraphState{RequestID: "request", RawQuery: "教务处选课规定", Intent: intent,
		Slots: map[string]string{}, AsOf: time.Now().UTC(), Principal: auth.Principal{UserID: "student",
			Role: auth.RoleStudent, DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC})}}
	requirements := []evidence.CoverageRequirement{{Key: "answer", Required: true, DepartmentID: fact.DepartmentJWC}}
	route, tasks, _ := runtime.validateAndBuildRoute(state, routeProposal, requirements)
	if len(tasks) != 1 || tasks[0].DepartmentID != fact.DepartmentJWC || len(route.Rejected) != 0 {
		t.Fatalf("route=%#v tasks=%#v", route, tasks)
	}

	state.Principal.DepartmentScope = auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentCWC})
	route, tasks, _ = runtime.validateAndBuildRoute(state, routeProposal, requirements)
	if len(tasks) != 0 || len(route.Rejected) != 1 || route.Rejected[0].Reason != "principal_scope_denied" {
		t.Fatalf("out-of-scope route=%#v tasks=%#v", route, tasks)
	}
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
