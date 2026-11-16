package campusgraph

import (
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
)

func validatedDepartmentSummaries(results []department.DepartmentResult, allowlist evidence.CitationAllowlist) []DepartmentSummary {
	summaries := []DepartmentSummary{}
	for _, result := range results {
		if !result.SummaryGenerated || result.Summary == "" || len(result.SummaryEvidenceIDs) == 0 {
			continue
		}
		refs := evidence.ValidateCitations(result.SummaryEvidenceIDs, allowlist)
		if len(refs.Invalid) > 0 || len(refs.Duplicates) > 0 {
			continue
		}
		hint := DepartmentSummary{DepartmentID: result.DepartmentID, Summary: result.Summary, NonAuthoritative: true}
		valid := true
		for _, id := range result.SummaryEvidenceIDs {
			item, ok := allowlist[id]
			if !ok || !item.Citable || item.DepartmentID != result.DepartmentID {
				valid = false
				break
			}
			hint.EvidenceIDs = append(hint.EvidenceIDs, id)
			hint.Sources = append(hint.Sources, citationFromEvidence("", item))
		}
		if valid {
			summaries = append(summaries, hint)
		}
	}
	return summaries
}
