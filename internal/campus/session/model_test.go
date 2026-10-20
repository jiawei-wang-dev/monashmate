package session

import (
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestMergePriorityExplicitThenStructuredThenSession(t *testing.T) {
	stored := Empty("session-1", "user-1")
	stored.CurrentIntent = "old"
	stored.Slots = map[string]string{"department": "dept_jwc", "course": "old-course"}
	structuredIntent, explicitIntent := "structured", "explicit"
	merged := Merge(stored,
		Patch{CurrentIntent: &structuredIntent, Slots: map[string]string{"department": "dept_finance", "semester": "S1"}},
		Patch{CurrentIntent: &explicitIntent, Slots: map[string]string{"department": "dept_zfxy", "semester": "S2"},
			CurrentDepartmentScope: []fact.DepartmentID{fact.DepartmentZFXY}})
	if merged.CurrentIntent != "explicit" || merged.Slots["department"] != "dept_zfxy" ||
		merged.Slots["semester"] != "S2" || merged.Slots["course"] != "old-course" {
		t.Fatalf("merge priority violated: %#v", merged)
	}
	if merged.UserID != "user-1" || merged.SessionID != "session-1" {
		t.Fatalf("merge changed ownership: %#v", merged)
	}
}
