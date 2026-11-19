package campusgraph

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestRefundWorkflowKeepsVerifiedPolicyOnLookupFailure(t *testing.T) {
	query := "How can I order an academic transcript and where is my refund?"
	ids := refundWorkflowDepartments(query)
	if len(ids) != 2 || refundStatusRequested("Can I get a refund for overpaid course fees?") {
		t.Fatal("personal status and general policy were not separated")
	}
	finance := department.DepartmentTask{DepartmentID: fact.DepartmentCWC, TaskID: "finance", RefundStatusLookup: true}
	state := CampusGraphState{DepartmentTasks: []department.DepartmentTask{{DepartmentID: fact.DepartmentJWC, TaskID: "academic"}, finance}}
	if !refundStatusQuestion.MatchString(scopedDepartmentQuery(CampusGraphState{RawQuery: query}, ids, fact.DepartmentCWC)) {
		t.Fatal("finance task did not receive its own clause")
	}
	result := CampusFinalResult{Outcome: OutcomeAnswered, Answer: "Order online. [E1]", Citations: []Citation{{DisplayID: "E1"}}, Verification: VerificationResult{Passed: true}}
	renderRefundStatus(state, &result)
	if result.Outcome != OutcomeLimited || result.Verification.Passed || len(result.Citations) != 1 || !strings.Contains(result.Answer, "Order online. [E1]") || !strings.Contains(result.Answer, "could not confirm") {
		t.Fatalf("verified policy was lost: %+v", result)
	}
}

func TestStandaloneRefundStatusRunsWithoutIntentOrSynthesisModels(t *testing.T) {
	intent := intentModelFunc(func(context.Context, IntentModelInput) (IntentProposal, error) {
		t.Fatal("intent model was called")
		return IntentProposal{}, nil
	})
	route := routeModelFunc(func(context.Context, RouteModelInput) (RouteProposal, error) {
		t.Fatal("route model was called")
		return RouteProposal{}, nil
	})
	synth := synthesisModelFunc(func(context.Context, SynthesisInput) (AnswerDraft, error) {
		t.Fatal("synthesis model was called")
		return AnswerDraft{}, nil
	})
	calls := 0
	fanout := fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
		calls++
		if len(tasks) != 1 || tasks[0].OperationID() != department.GetMyRefundStatus || tasks[0].DepartmentID != fact.DepartmentCWC {
			t.Fatalf("wrong task: %+v", tasks)
		}
		return department.FanoutResult{Status: department.FanoutSuccess, Results: []department.DepartmentResult{{DepartmentID: tasks[0].DepartmentID, TaskID: tasks[0].TaskID, Status: department.StatusSuccess, RefundStatus: "paid", Business: &department.BusinessResult{Operation: department.GetMyRefundStatus, TaskID: tasks[0].TaskID, OwnerID: tasks[0].Principal.UserID, Source: "finance_projection", ObservedAt: time.Now().UTC(), Status: "paid"}}}}, nil
	})
	runtime := newTestRuntime(t, intent, route, nil, fanout, synth, &testSessionService{}, GlobalRetryBudget{})
	request := testRequest()
	request.RawQuery = "Where is my refund?"
	request.Principal.Role = auth.RoleStudent
	request.Principal.DepartmentScope = auth.NewDepartmentScope(true, nil)
	result, err := runtime.Run(context.Background(), request)
	if err != nil || result.Outcome != OutcomeAnswered || !result.Verification.Passed || !strings.Contains(result.Answer, "**paid**") || calls != 1 || len(result.Citations) != 0 {
		t.Fatalf("result=%+v err=%v calls=%d", result, err, calls)
	}
	request.Principal.DepartmentScope = auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC})
	result, err = runtime.Run(context.Background(), request)
	if err != nil || result.Outcome != OutcomeFallback || calls != 1 {
		t.Fatalf("restricted user reached finance: %+v %v", result, err)
	}
}

func TestRefundDemoIsLabelledAndUsesAUDCents(t *testing.T) {
	state := CampusGraphState{DepartmentTasks: []department.DepartmentTask{{TaskID: "demo", DepartmentID: fact.DepartmentCWC, RefundStatusLookup: true}}, DepartmentResults: []department.DepartmentResult{{TaskID: "demo", DepartmentID: fact.DepartmentCWC, Status: department.StatusSuccess, RefundStatus: "paid", RefundDemo: &department.RefundDemo{Reference: "DEMO-TEST", AmountMinor: 125050, Currency: "AUD", Scenario: "Synthetic example", SourceURL: "https://www.monash.edu/students/admin/fees/refunds-remission-credit/apply-refund"}}}}
	state.DepartmentTasks[0].Principal = auth.Principal{UserID: "demo-owner", Role: auth.RoleStudent, DepartmentScope: auth.NewDepartmentScope(true, nil)}
	state.DepartmentTasks[0].AllowedDepartments = []fact.DepartmentID{fact.DepartmentCWC}
	state.DepartmentTasks[0].ExecutionMode = "online"
	demo := state.DepartmentResults[0].RefundDemo
	demo.UserID = "demo-owner"
	demo.Status = "paid"
	state.DepartmentResults[0].Business = &department.BusinessResult{Operation: department.GetMyRefundStatus, TaskID: "demo", OwnerID: "demo-owner", Source: "local_demo", ObservedAt: time.Now().UTC(), Status: "paid", Demo: demo}
	result := CampusFinalResult{}
	renderRefundStatus(state, &result)
	for _, text := range []string{"DEMO DATA", "AUD $1250.50", "fictional", "DEMO-TEST", "monash.edu"} {
		if !strings.Contains(result.Answer, text) {
			t.Fatalf("missing %s", text)
		}
	}
}
