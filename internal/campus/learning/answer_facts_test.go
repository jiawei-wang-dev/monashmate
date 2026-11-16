package learning

import (
	"testing"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

func TestReplayChecksAnswerFactsIndependentlyOfVerification(t *testing.T) {
	item := ReplayCase{Expectations: ReplayExpectations{RequiredFacts: []string{"30 days"}, ForbiddenClaims: []string{"all fees are refundable"}}}
	for _, tc := range []struct {
		answer string
		passed bool
	}{
		{"Allow 30 days.", true},
		{"Allow 130 days.", false},
		{"Allow 30 days. All fees are refundable.", false},
		{"The right document is cited.", false},
	} {
		output := graph.CampusFinalResult{Answer: tc.answer}
		result := evaluateReplay(item, output, 0)
		if result.Passed != tc.passed {
			t.Fatalf("%q: passed=%v", tc.answer, result.Passed)
		}
	}
}

func TestAnswerPhrasesRetainChineseAndNumberBoundaries(t *testing.T) {
	if !containsAnswerPhrase("严禁涉水拍照，请注意安全。", "涉水拍照") {
		t.Fatal("Chinese phrase was lost")
	}
	if containsAnswerPhrase("Allow 130 days.", "30 days") {
		t.Fatal("numeric substring accepted")
	}
}
