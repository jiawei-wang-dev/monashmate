package campusgraph

import (
	"slices"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestEnglishDepartmentTopics(t *testing.T) {
	tests := []struct {
		query string
		want  fact.DepartmentID
	}{
		{"How can I order an academic transcript?", fact.DepartmentJWC},
		{"Can I borrow books from the library?", fact.DepartmentXSC},
		{"Can I get a refund for overpaid course fees?", fact.DepartmentCWC},
		{"Where can I see my payslips?", fact.DepartmentRSC},
		{"What are the compulsory graduate research modules?", fact.DepartmentYJSY},
		{"Am I eligible for semester exchange?", fact.DepartmentZFXY},
		{"How do I request urgent accommodation maintenance?", fact.DepartmentHQAQ},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			got := detectCampusDepartments(tt.query)
			if !slices.Equal(got, []fact.DepartmentID{tt.want}) {
				t.Fatalf("departments = %v, want %s", got, tt.want)
			}
		})
	}
}
