package evidence

import (
	"fmt"
	"sort"
	"strings"

	sharedevidence "github.com/jiawei-wang-dev/WatchOps-Lite/internal/evidence"
)

type CitationValidation struct {
	Valid      []EvidenceID `json:"valid"`
	Invalid    []EvidenceID `json:"invalid"`
	Duplicates []EvidenceID `json:"duplicates"`
}

func ValidateCitations(ids []EvidenceID, allowlist CitationAllowlist) CitationValidation {
	values := make([]string, 0, len(ids))
	for _, id := range ids {
		values = append(values, string(id))
	}
	allowed := make(map[string]struct{}, len(allowlist))
	for id := range allowlist {
		allowed[string(id)] = struct{}{}
	}
	validated := sharedevidence.ValidateReferences(values, allowed)
	return CitationValidation{Valid: toEvidenceIDs(validated.Valid), Invalid: toEvidenceIDs(validated.Invalid),
		Duplicates: toEvidenceIDs(validated.Duplicates)}
}

func BuildCoverage(requirements []CoverageRequirement, evidence []GovernedEvidence) CoverageReport {
	report := CoverageReport{Complete: true, Requirements: append([]CoverageRequirement(nil), requirements...),
		EvidenceByRequirement: make(map[string][]EvidenceID, len(requirements))}
	for _, requirement := range requirements {
		requirement.Key = strings.TrimSpace(requirement.Key)
		for _, item := range evidence {
			if !item.Citable || requirement.DepartmentID != "" && item.DepartmentID != requirement.DepartmentID ||
				!contains(item.RequirementKeys, requirement.Key) {
				continue
			}
			report.EvidenceByRequirement[requirement.Key] = append(report.EvidenceByRequirement[requirement.Key], item.ID)
		}
		sort.Slice(report.EvidenceByRequirement[requirement.Key], func(i, j int) bool {
			return report.EvidenceByRequirement[requirement.Key][i] < report.EvidenceByRequirement[requirement.Key][j]
		})
		if len(report.EvidenceByRequirement[requirement.Key]) > 0 {
			report.Satisfied = append(report.Satisfied, requirement.Key)
		} else if requirement.Required {
			report.Complete = false
			report.Missing = append(report.Missing, requirement.Key)
		} else {
			report.OptionalMissing = append(report.OptionalMissing, requirement.Key)
		}
	}
	return report
}

func validateRequirements(requirements []CoverageRequirement) error {
	seen := make(map[string]struct{}, len(requirements))
	for _, requirement := range requirements {
		key := strings.TrimSpace(requirement.Key)
		if key == "" {
			return fmt.Errorf("%w: coverage requirement key is required", ErrInvalidArgument)
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("%w: duplicate coverage requirement %q", ErrInvalidArgument, key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func contains(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func toEvidenceIDs(values []string) []EvidenceID {
	result := make([]EvidenceID, 0, len(values))
	for _, value := range values {
		result = append(result, EvidenceID(value))
	}
	return result
}
