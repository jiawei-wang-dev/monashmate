package campusgraph

import (
	"context"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"testing"
	"time"
)

func TestNodeBudgetsReserveTimeForVerificationAndFinalization(t *testing.T) {
	r := Runtime{config: Config{Timeout: 25 * time.Second}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	child, stop := r.nodeContext(ctx, .16, 7*time.Second)
	defer stop()
	deadline, _ := child.Deadline()
	if d := time.Until(deadline); d > time.Second || d < 800*time.Millisecond {
		t.Fatalf("synthesis budget=%s", d)
	}
	exhausted, done := r.nodeContext(ctx, .36, 15*time.Second)
	defer done()
	<-exhausted.Done()
	if ctx.Err() != nil {
		t.Fatal("node consumed finalization budget")
	}
}

func TestSlowCrossDepartmentSynthesisFinalizesWithinRequestDeadline(t *testing.T) {
	fanout := fanoutFunc(func(ctx context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
		select {
		case <-ctx.Done():
			return department.FanoutResult{}, ctx.Err()
		case <-time.After(80 * time.Millisecond):
		}
		return successfulFanout(tasks), nil
	})
	synth := synthesisModelFunc(func(ctx context.Context, _ SynthesisInput) (AnswerDraft, error) {
		<-ctx.Done()
		return AnswerDraft{}, ctx.Err()
	})
	runtime := newHappyRuntimeWithConfig(t, nil, fanout, synth, 600*time.Millisecond)
	request := testRequest()
	request.RawQuery = "How do I order an academic transcript and request a refund for overpaid course fees?"
	request.StructuredInput.RequestedDepartments = []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentCWC}
	request.Principal.DepartmentScope = auth.NewDepartmentScope(true, nil)
	started := time.Now()
	result, err := runtime.Run(context.Background(), request)
	if err != nil || result.Outcome == OutcomeFailed || len(result.Citations) == 0 {
		t.Fatalf("timed out instead of returning checked excerpts: %+v %v", result, err)
	}
	if time.Since(started) >= 600*time.Millisecond {
		t.Fatal("finalization reserve consumed")
	}
}

func TestSlowSemanticVerificationReturnsHumanReviewBeforeDeadline(t *testing.T) {
	fanout := fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
		return successfulFanout(tasks), nil
	})
	runtime := newHappyRuntimeWithConfig(t, nil, fanout, DeterministicModels{}, 500*time.Millisecond)
	runtime.judge = semanticJudgeFunc(func(ctx context.Context, _ Claim, _ []evidence.GovernedEvidence) (SemanticSupport, error) {
		<-ctx.Done()
		return SemanticUncertain, ctx.Err()
	})
	result, err := runtime.Run(context.Background(), testRequest())
	if err != nil || result.Outcome != OutcomeHITL || result.Verification.Passed {
		t.Fatalf("unverified answer escaped or request timed out: %+v %v", result, err)
	}
}
