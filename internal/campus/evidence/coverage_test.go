package evidence

import (
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestBuildCoverage(t *testing.T) {
	tests := []struct {
		name            string
		requirements    []CoverageRequirement
		evidence        []GovernedEvidence
		complete        bool
		missing         int
		optionalMissing int
	}{
		{name: "all required", requirements: []CoverageRequirement{{Key: "a", Required: true}}, evidence: []GovernedEvidence{covered("1", "a", "", true)}, complete: true},
		{name: "missing required", requirements: []CoverageRequirement{{Key: "a", Required: true}}, complete: false, missing: 1},
		{name: "optional missing", requirements: []CoverageRequirement{{Key: "a"}}, complete: true, optionalMissing: 1},
		{name: "wrong department", requirements: []CoverageRequirement{{Key: "a", Required: true, DepartmentID: "dept-1"}}, evidence: []GovernedEvidence{covered("1", "a", "dept-2", true)}, complete: false, missing: 1},
		{name: "non citable", requirements: []CoverageRequirement{{Key: "a", Required: true}}, evidence: []GovernedEvidence{covered("1", "a", "", false)}, complete: false, missing: 1},
		{name: "one key does not cover another", requirements: []CoverageRequirement{{Key: "a", Required: true}, {Key: "b", Required: true}}, evidence: []GovernedEvidence{covered("1", "a", "", true), covered("2", "a", "", true)}, complete: false, missing: 1},
		{name: "cross department complete", requirements: []CoverageRequirement{{Key: "a", Required: true, DepartmentID: "dept-1"}, {Key: "b", Required: true, DepartmentID: "dept-2"}}, evidence: []GovernedEvidence{covered("1", "a", "dept-1", true), covered("2", "b", "dept-2", true)}, complete: true},
		{name: "cross department partial", requirements: []CoverageRequirement{{Key: "a", Required: true, DepartmentID: "dept-1"}, {Key: "b", Required: true, DepartmentID: "dept-2"}}, evidence: []GovernedEvidence{covered("1", "a", "dept-1", true)}, complete: false, missing: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			report := BuildCoverage(test.requirements, test.evidence)
			if report.Complete != test.complete || len(report.Missing) != test.missing || len(report.OptionalMissing) != test.optionalMissing {
				t.Fatalf("unexpected coverage: %#v", report)
			}
		})
	}
}

func covered(id, key string, department fact.DepartmentID, citable bool) GovernedEvidence {
	return GovernedEvidence{RawEvidence: RawEvidence{ID: EvidenceID("EV-" + id), DepartmentID: department,
		RequirementKeys: []string{key}}, Citable: citable}
}
