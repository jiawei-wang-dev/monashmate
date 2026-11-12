package campusgraph

import (
	"context"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

// DeterministicModels is a dependency-free structured test/runtime fallback.
// It verifies graph mechanics; it is not evidence of real LLM reasoning quality.
type DeterministicModels struct{}

func (DeterministicModels) Recognize(_ context.Context, input IntentModelInput) (IntentProposal, error) {
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return IntentProposal{Type: IntentFallback, ReasonCode: "empty_query"}, nil
	}
	proposal := IntentProposal{Type: IntentKnowledgeQuery, Slots: explicitKeyValueSlots(query), Confidence: .8,
		ReasonCode: "deterministic_campus_rule"}
	if input.PendingQuestion != "" {
		proposal.Type = IntentClarificationResponse
	}
	lower := strings.ToLower(query)
	if (strings.Contains(lower, "withdraw") || strings.Contains(query, "退课")) &&
		(strings.Contains(lower, "refund") || strings.Contains(query, "退费")) {
		proposal.Domain, proposal.Action = "withdrawal_refund", "withdrawal_refund"
		proposal.Type = IntentMultiDepartmentQuery
	}
	if strings.Contains(lower, " and ") || strings.Contains(query, "以及") || strings.Contains(query, "同时") {
		proposal.Type = IntentMultiDepartmentQuery
	}
	return enrichIntentProposal(query, proposal), nil
}

func (DeterministicModels) Plan(_ context.Context, input RouteModelInput) (RouteProposal, error) {
	departments := append([]fact.DepartmentID(nil), input.Structured.RequestedDepartments...)
	departments = append(departments, input.Intent.Entities.Departments...)
	query := strings.ToLower(input.Query)
	rules := []struct {
		id       fact.DepartmentID
		keywords []string
	}{
		{fact.DepartmentJWC, []string{"dept_jwc", "教务", "graduate research milestone", "course", "enrol", "withdraw", "退课", "选课"}},
		{fact.DepartmentXSC, []string{"dept_xsc", "学生处", "student affairs", "counselling", "counseling", "奖学金"}},
		{fact.DepartmentCWC, []string{"dept_cwc", "财务", "refund", "tuition", "退费", "学费"}},
		{fact.DepartmentRSC, []string{"dept_rsc", "人事", "staff", "human resource"}},
		{fact.DepartmentYJSY, []string{"dept_yjsy", "研究生院", "graduate school"}},
		{fact.DepartmentZFXY, []string{"dept_zfxy", "中法", "sino-french", "开题"}},
		{fact.DepartmentHQAQ, []string{"dept_hqaq", "后勤", "安全", "宿舍", "emergency", "residence", "accommodation", "报修"}},
	}
	if len(departments) == 0 {
		for _, rule := range rules {
			for _, keyword := range rule.keywords {
				if strings.Contains(query, strings.ToLower(keyword)) {
					departments = append(departments, rule.id)
					break
				}
			}
		}
	}
	departments = uniqueDepartments(departments)
	requirements := make([]evidence.CoverageRequirement, 0, len(departments))
	for _, departmentID := range departments {
		requirements = append(requirements, evidence.CoverageRequirement{Key: "answer_" + string(departmentID),
			Description: "authoritative answer from " + string(departmentID), Required: true, DepartmentID: departmentID})
	}
	return RouteProposal{Departments: departments, Requirements: requirements, Confidence: .75,
		Reasons: []string{"deterministic keyword route"}}, nil
}

func (DeterministicModels) Generate(_ context.Context, input SynthesisInput) (AnswerDraft, error) {
	draft := AnswerDraft{Claims: []Claim{}, UsedEvidenceIDs: []evidence.EvidenceID{},
		MissingRequirements: append([]string(nil), input.Context.Coverage.Missing...), Confidence: .8}
	for _, requirement := range input.Requirements {
		ids := input.Context.Coverage.EvidenceByRequirement[requirement.Key]
		if len(ids) == 0 {
			continue
		}
		var id evidence.EvidenceID
		var text string
		for _, item := range input.Context.Evidence {
			candidate := evidence.EvidenceID(item.ID)
			for _, eligible := range ids {
				if eligible == candidate {
					if content := strings.TrimSpace(item.Content); content != "" {
						id, text = candidate, content
					}
					break
				}
			}
			if id != "" {
				break
			}
		}
		if text == "" {
			continue
		}
		draft.Claims = append(draft.Claims, Claim{ClaimID: "claim-" + requirement.Key, Type: ClaimFactual,
			Text: text, EvidenceIDs: []evidence.EvidenceID{id}, RequirementKeys: []string{requirement.Key}})
		draft.UsedEvidenceIDs = append(draft.UsedEvidenceIDs, id)
	}
	parts := make([]string, 0, len(draft.Claims))
	for _, claim := range draft.Claims {
		parts = append(parts, claim.Text)
	}
	draft.AnswerText = strings.Join(parts, "\n")
	return draft, nil
}

func explicitKeyValueSlots(query string) map[string]string {
	result := map[string]string{}
	for _, field := range strings.Fields(query) {
		parts := strings.SplitN(field, "=", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[0]) != "" && strings.TrimSpace(parts[1]) != "" {
			result[strings.TrimSpace(parts[0])] = strings.Trim(strings.TrimSpace(parts[1]), ",.;，。；")
		}
	}
	return result
}
