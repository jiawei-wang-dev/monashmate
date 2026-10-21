package release

import (
	"context"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

func TestReleaseConfigKillSwitchAndStableAssignment(t *testing.T) {
	config := Config{Mode: ModeGray, GrayPercent: 17, KillSwitch: true}
	if err := config.Validate(); err != nil || config.EffectiveMode() != ModeLegacy {
		t.Fatalf("config=%#v error=%v", config, err)
	}
	first, err := Assignment("user-1", "session-a", 17)
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 20; index++ {
		next, nextErr := Assignment("user-1", "different-session", 17)
		if nextErr != nil || next != first {
			t.Fatalf("unstable assignment: first=%v next=%v error=%v", first, next, nextErr)
		}
	}
	switcher := NewKillSwitch(false)
	if switcher.Enabled() {
		t.Fatal("kill switch unexpectedly enabled")
	}
	switcher.Enable()
	if !switcher.Enabled() {
		t.Fatal("kill switch did not fail safe")
	}
}

type shadowExecutor struct{ request graph.Request }

func (s *shadowExecutor) Run(_ context.Context, request graph.Request) (graph.CampusFinalResult, error) {
	s.request = request
	return graph.CampusFinalResult{Outcome: graph.OutcomeAnswered}, nil
}

func TestShadowRunnerForcesReplayIsolation(t *testing.T) {
	executor := &shadowExecutor{}
	runner, err := NewShadowRunner(executor)
	if err != nil {
		t.Fatal(err)
	}
	_, err = runner.Run(context.Background(), graph.Request{RequestID: "r", SessionID: "s", RawQuery: "q",
		AsOf: time.Now(), Principal: auth.Principal{UserID: "u", Role: auth.RoleStudent}})
	if err != nil {
		t.Fatal(err)
	}
	if executor.request.ExecutionMode != graph.ExecutionModeReplay || executor.request.Replay == nil {
		t.Fatalf("shadow request was not isolated: %#v", executor.request)
	}
}
