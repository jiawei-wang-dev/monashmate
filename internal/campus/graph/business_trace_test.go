package campusgraph

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

type recordingBusinessTrace struct {
	mu          sync.Mutex
	start       BusinessTraceStart
	events      []BusinessTraceEvent
	completion  BusinessTraceCompletion
	startErr    error
	appendErr   error
	completeErr error
}

func (r *recordingBusinessTrace) Start(_ context.Context, value BusinessTraceStart) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.start = value
	if r.startErr != nil {
		return "", r.startErr
	}
	return "ctr_test", nil
}
func (r *recordingBusinessTrace) Append(_ context.Context, _ string, value BusinessTraceEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, value)
	return r.appendErr
}
func (r *recordingBusinessTrace) Complete(_ context.Context, _ string, value BusinessTraceCompletion) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.completion = value
	return r.completeErr
}

func TestRuntimePersistsBusinessTraceLifecycle(t *testing.T) {
	recorder := &recordingBusinessTrace{}
	runtime := newHappyRuntime(t, nil, nil)
	runtime.config.BusinessTrace = recorder
	runtime.config.StrategyVersions = DefaultStrategyVersions()
	result, err := runtime.Run(context.Background(), testRequest())
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.TraceID != "ctr_test" || result.ResponseID != "resp_request-1" {
		t.Fatalf("trace identity = %#v", result)
	}
	if recorder.start.Query == "" || recorder.start.Principal.SubjectHash == "" || recorder.start.Principal.Role == "" {
		t.Fatalf("trace start = %#v", recorder.start)
	}
	eventTypes := map[BusinessEventType]bool{}
	for _, event := range recorder.events {
		eventTypes[event.Type] = true
	}
	for _, expected := range []BusinessEventType{EventIntentCompleted, EventRouteCompleted, EventMemoryCompleted,
		EventDepartmentCompleted, EventContextCompleted, EventSynthesisCompleted, EventVerifyCompleted, EventFinalizeCompleted} {
		if !eventTypes[expected] {
			t.Errorf("missing event %s", expected)
		}
	}
	if recorder.completion.Status != "completed" || recorder.completion.Snapshot.Verification.Outcome != VerificationPass ||
		len(recorder.completion.Snapshot.Evidence) == 0 || len(recorder.completion.Snapshot.Finalize.DisplayMapping) == 0 {
		t.Fatalf("completion = %#v", recorder.completion)
	}
}

func TestBusinessTraceFailureDoesNotFailAnswerAndTimeoutCompletesTrace(t *testing.T) {
	recorder := &recordingBusinessTrace{appendErr: errors.New("trace unavailable"), completeErr: errors.New("trace unavailable")}
	runtime := newHappyRuntime(t, nil, nil)
	runtime.config.BusinessTrace = recorder
	result, err := runtime.Run(context.Background(), testRequest())
	if err != nil || result.Outcome != OutcomeAnswered || !result.Trace.Degraded.TraceUnavailable {
		t.Fatalf("result/error = %#v / %v", result, err)
	}
	recorder = &recordingBusinessTrace{startErr: errors.New("trace unavailable")}
	runtime = newHappyRuntime(t, nil, nil)
	runtime.config.BusinessTrace = recorder
	result, err = runtime.Run(context.Background(), testRequest())
	if err != nil || result.Outcome != OutcomeAnswered || !result.Trace.Degraded.TraceUnavailable || result.TraceID != "" {
		t.Fatalf("trace start degradation result/error = %#v / %v", result, err)
	}

	recorder = &recordingBusinessTrace{}
	blocking := fanoutFunc(func(ctx context.Context, _ []department.DepartmentTask) (department.FanoutResult, error) {
		<-ctx.Done()
		return department.FanoutResult{}, ctx.Err()
	})
	runtime = newHappyRuntimeWithConfig(t, nil, blocking, defaultSynthesis(), 20*time.Millisecond)
	runtime.config.BusinessTrace = recorder
	_, err = runtime.Run(context.Background(), testRequest())
	if !errors.Is(err, context.DeadlineExceeded) || recorder.completion.Status != "aborted" || recorder.completion.ErrorCode != "TIMEOUT" {
		t.Fatalf("timeout error/completion = %v / %#v", err, recorder.completion)
	}
}

func TestHITLCompletesBusinessTrace(t *testing.T) {
	recorder := &recordingBusinessTrace{}
	alwaysFake := synthesisModelFunc(func(context.Context, SynthesisInput) (AnswerDraft, error) {
		return AnswerDraft{Claims: []Claim{{ClaimID: "bad", Type: ClaimFactual, Text: "bad",
			EvidenceIDs: []evidence.EvidenceID{"EV-fake"}, RequirementKeys: []string{"answer"}}},
			UsedEvidenceIDs: []evidence.EvidenceID{"EV-fake"}}, nil
	})
	runtime := newHappyRuntime(t, nil, nil, alwaysFake)
	runtime.config.BusinessTrace = recorder
	result, err := runtime.Run(context.Background(), testRequest())
	if err != nil || result.Outcome != OutcomeHITL || recorder.completion.Status != "hitl" {
		t.Fatalf("result/completion/error = %#v / %#v / %v", result, recorder.completion, err)
	}
}

func TestReplayModeDoesNotReadOrWriteLiveSessionOrMemory(t *testing.T) {
	sessions := &testSessionService{}
	memoryCalls := 0
	runtime := newTestRuntime(t, defaultIntent(), defaultRoute(), memoryServiceFunc(func(context.Context, auth.Principal, memory.Query) ([]memory.Candidate, error) {
		memoryCalls++
		return nil, nil
	}), fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
		for _, task := range tasks {
			if task.ExecutionMode != string(ExecutionModeReplay) {
				t.Fatalf("task mode = %q", task.ExecutionMode)
			}
		}
		return successfulFanout(tasks), nil
	}), defaultSynthesis(), sessions, GlobalRetryBudget{MaxSynthesisRetries: 1})
	request := testRequest()
	request.ExecutionMode = ExecutionModeReplay
	request.Replay = &ReplaySnapshot{SessionFocus: &session.Focus{CurrentIntent: string(IntentKnowledgeQuery), Slots: map[string]string{"term": "S1"}}}
	result, err := runtime.Run(context.Background(), request)
	if err != nil || result.Outcome != OutcomeAnswered {
		t.Fatalf("result/error = %#v / %v", result, err)
	}
	if sessions.loads != 0 || sessions.merges != 0 || memoryCalls != 0 {
		t.Fatalf("live side effects loads/merges/memory = %d/%d/%d", sessions.loads, sessions.merges, memoryCalls)
	}
}
