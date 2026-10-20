package compat

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

func TestCampusFeedbackFrozenContractRequiresServerTraceBinding(t *testing.T) {
	var request CampusFeedbackRequest
	if err := json.Unmarshal([]byte(`{"session_id":"session-example","query":"q","answer":"a","signal":"up"}`), &request); err != nil {
		t.Fatal(err)
	}
	if _, err := MapCampusFeedback(request, CampusFeedbackBinding{}); !errors.Is(err, ErrCampusFeedbackTraceBindingRequired) {
		t.Fatalf("missing binding error = %v", err)
	}
	mapped, err := MapCampusFeedback(request, CampusFeedbackBinding{TraceID: "trace-1", ResponseID: "response-1"})
	if err != nil || mapped.Type != learning.FeedbackHelpful || mapped.TraceID != "trace-1" {
		t.Fatalf("mapped/error = %#v / %v", mapped, err)
	}
}

func TestCampusFeedbackCompatibilityRejectsImplicitAndUnknownSignals(t *testing.T) {
	for _, signal := range []string{"copy", "unknown", ""} {
		_, err := MapCampusFeedback(CampusFeedbackRequest{Signal: signal}, CampusFeedbackBinding{TraceID: "t", ResponseID: "r"})
		if !errors.Is(err, learning.ErrInvalidArgument) {
			t.Fatalf("signal %q error = %v", signal, err)
		}
	}
}
