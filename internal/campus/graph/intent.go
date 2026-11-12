package campusgraph

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

func mergeIntent(proposal IntentProposal, structured StructuredInput, focus session.Focus, focusAvailable bool,
	policy IntentConfidencePolicy) IntentResult {
	result := IntentResult{Type: IntentKnowledgeQuery, Slots: map[string]string{}, Confidence: proposal.Confidence,
		ReasonCode: strings.TrimSpace(proposal.ReasonCode), Entities: cloneIntentEntities(proposal.Entities)}
	if focusAvailable {
		result.Type = normalizeIntentType(IntentType(focus.CurrentIntent))
		result.Slots = cloneStrings(focus.Slots)
	}
	if validIntentType(structured.IntentType) {
		result.Type = structured.IntentType
	}
	if strings.TrimSpace(structured.Domain) != "" {
		result.Domain = strings.TrimSpace(structured.Domain)
	}
	if strings.TrimSpace(structured.Action) != "" {
		result.Action = strings.TrimSpace(structured.Action)
	}
	mergeStrings(result.Slots, structured.Slots)
	// The proposal is extracted from the current explicit utterance and has the
	// highest business-input precedence. Its schema deliberately has no auth fields.
	if validIntentType(proposal.Type) {
		result.Type = proposal.Type
	}
	if strings.TrimSpace(proposal.Domain) != "" {
		result.Domain = strings.TrimSpace(proposal.Domain)
	}
	if strings.TrimSpace(proposal.Action) != "" {
		result.Action = strings.TrimSpace(proposal.Action)
	}
	mergeStrings(result.Slots, proposal.Slots)
	result.Entities = cloneIntentEntities(proposal.Entities)
	result.RequiredSlots = uniqueStrings(proposal.RequiredSlots)
	for _, key := range result.RequiredSlots {
		if strings.TrimSpace(result.Slots[key]) == "" {
			result.MissingSlots = append(result.MissingSlots, key)
		}
	}
	sort.Strings(result.MissingSlots)
	switch {
	case result.Type == IntentFallback:
		result.Decision = DecisionFallback
	case len(result.MissingSlots) > 0:
		result.Decision = DecisionClarify
	case result.Confidence < policy.Medium:
		result.Decision = DecisionClarify
		result.ReasonCode = "low_confidence"
	default:
		result.Decision = DecisionProceed
	}
	return result
}

func buildClarification(intent IntentResult) *Clarification {
	if intent.Decision != DecisionClarify {
		return nil
	}
	if len(intent.MissingSlots) == 0 {
		return &Clarification{Question: "Which campus service, department or document are you asking about?"}
	}
	return &Clarification{Question: fmt.Sprintf("Please provide these details: %s.", strings.Join(intent.MissingSlots, ", ")),
		MissingSlots: append([]string(nil), intent.MissingSlots...)}
}

func normalizeIntentConfidencePolicy(policy IntentConfidencePolicy) IntentConfidencePolicy {
	if policy.High <= 0 || policy.High > 1 {
		policy.High = 0.75
	}
	if policy.Medium <= 0 || policy.Medium >= policy.High {
		policy.Medium = 0.50
	}
	return policy
}

func cloneIntentEntities(source IntentEntities) IntentEntities {
	return IntentEntities{
		Departments: append([]fact.DepartmentID(nil), source.Departments...),
		Document:    strings.TrimSpace(source.Document),
		Date:        strings.TrimSpace(source.Date),
		Location:    strings.TrimSpace(source.Location),
		Keywords:    uniqueStrings(source.Keywords),
	}
}

func validIntentType(value IntentType) bool {
	switch value {
	case IntentKnowledgeQuery, IntentMultiDepartmentQuery, IntentClarificationResponse, IntentFallback:
		return true
	default:
		return false
	}
}

func normalizeIntentType(value IntentType) IntentType {
	if validIntentType(value) {
		return value
	}
	return IntentKnowledgeQuery
}

func cloneStructured(source StructuredInput) StructuredInput {
	result := source
	result.Slots = cloneStrings(source.Slots)
	result.RequestedDepartments = append(result.RequestedDepartments[:0:0], source.RequestedDepartments...)
	result.Metadata = cloneStrings(source.Metadata)
	return result
}

func cloneStrings(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func mergeStrings(target, source map[string]string) {
	for key, value := range source {
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if key != "" && value != "" {
			target[key] = value
		}
	}
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
