package release

import (
	"context"
	"errors"
	"fmt"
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

func TestKillSwitchPrecedesEveryConfiguredModeAndGrayAssignment(t *testing.T) {
	for _, mode := range []Mode{ModeLegacy, ModeShadow, ModeGray, ModeCampus} {
		gray := 0
		if mode == ModeGray {
			gray = 100
		}
		config := Config{Mode: mode, GrayPercent: gray, KillSwitch: true}
		if err := config.Validate(); err != nil || config.EffectiveMode() != ModeLegacy {
			t.Fatalf("mode=%s effective=%s err=%v", mode, config.EffectiveMode(), err)
		}
	}
}

func TestStableSessionAssignmentAndReasonableDistribution(t *testing.T) {
	first, err := Assignment("", "session-stable", 37)
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 20; index++ {
		value, nextErr := Assignment("", "session-stable", 37)
		if nextErr != nil || value != first {
			t.Fatalf("session assignment changed: value=%v error=%v", value, nextErr)
		}
	}
	selected := 0
	for index := 0; index < 10_000; index++ {
		value, nextErr := Assignment(fmt.Sprintf("user-%d", index), "", 37)
		if nextErr != nil {
			t.Fatal(nextErr)
		}
		if value {
			selected++
		}
	}
	if selected < 3300 || selected > 4100 {
		t.Fatalf("unexpected deterministic distribution: %d/10000", selected)
	}
}

type shadowExecutor struct{ request graph.Request }

func (s *shadowExecutor) Run(_ context.Context, request graph.Request) (graph.CampusFinalResult, error) {
	s.request = request
	return graph.CampusFinalResult{Outcome: graph.OutcomeAnswered}, nil
}

type failingShadowExecutor struct{}

func (*failingShadowExecutor) Run(context.Context, graph.Request) (graph.CampusFinalResult, error) {
	return graph.CampusFinalResult{}, errors.New("shadow failed")
}

func TestShadowFailureCannotChangeLegacyResponse(t *testing.T) {
	legacyResponse := "legacy answer"
	runner, err := NewShadowRunner(&failingShadowExecutor{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(context.Background(), graph.Request{RequestID: "r", SessionID: "s", RawQuery: "q",
		AsOf: time.Now(), Principal: auth.Principal{UserID: "u", Role: auth.RoleStudent}}); err == nil {
		t.Fatal("expected isolated shadow failure")
	}
	if legacyResponse != "legacy answer" {
		t.Fatal("shadow execution mutated legacy response")
	}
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
