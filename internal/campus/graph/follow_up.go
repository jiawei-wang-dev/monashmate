package campusgraph

import (
	"regexp"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

var unresolvedReference = regexp.MustCompile(`(?i)\b(?:it|that|this|them|those|these)\b(?:\s+(?:digitally|electronically|online|later|now))?\s*[?!.。？！]|这个[？?。]|那个[？?。]`)

var followUpReference = regexp.MustCompile(`(?i)\b(it|that|this|those|these|them)\b|这个|那个|上述|这些|之前`)

func boundedTopic(value string) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) > 200 {
		runes = runes[:200]
	}
	return string(runes)
}
func permittedFocusDepartments(focus session.Focus, principal auth.Principal) []fact.DepartmentID {
	values := []fact.DepartmentID{}
	for _, id := range uniqueDepartments(focus.CurrentDepartmentScope) {
		if principal.DepartmentScope.Contains(id) {
			values = append(values, id)
		}
	}
	return values
}
func contextualFollowUp(state CampusGraphState) bool {
	return state.SessionFocusAvailable && state.RestoredSessionFocus.CurrentIntent == string(IntentKnowledgeQuery) &&
		followUpReference.MatchString(state.RawQuery) && boundedTopic(state.RestoredSessionFocus.CurrentEntities["topic"]) != "" &&
		len(detectCampusDepartments(state.RawQuery)) == 0 &&
		len(permittedFocusDepartments(state.RestoredSessionFocus, state.Principal)) == 1
}
func followUpRoute(state CampusGraphState) RouteProposal {
	if !contextualFollowUp(state) || state.Intent.Decision != DecisionProceed || state.Intent.Type != IntentKnowledgeQuery {
		return RouteProposal{}
	}
	previous := permittedFocusDepartments(state.RestoredSessionFocus, state.Principal)
	// An explicit current entity always takes precedence over the prior topic.
	for _, id := range state.Intent.Entities.Departments {
		if id != previous[0] {
			return RouteProposal{}
		}
	}
	return RouteProposal{Departments: previous, Confidence: state.Intent.Confidence,
		Requirements: ensureRequestedDepartmentRequirements(nil, previous), Reasons: []string{"conversation_reference_with_policy_validation"}}
}
func departmentQuery(state CampusGraphState, id fact.DepartmentID) string {
	if !contextualFollowUp(state) {
		return state.RawQuery
	}
	topic := boundedTopic(state.RestoredSessionFocus.CurrentEntities["topic"])
	if topic == "" {
		topic = strings.ReplaceAll(string(id), "-", " ")
	}
	return topic + ": " + state.RawQuery
}
func sessionEntities(state CampusGraphState, result CampusFinalResult) map[string]string {
	entities := safeEntities(state.Slots)
	// Store a bounded authoritative document title, never the raw user utterance
	// or a generated answer. The hint is not evidence and cannot grant scope.
	topics := map[string]bool{}
	for _, c := range result.Citations {
		if c.DocumentTitle != "" {
			topics[c.DocumentTitle] = true
		}
	}
	entities["topic"] = ""
	if len(topics) == 1 {
		for title := range topics {
			entities["topic"] = boundedTopic(title)
		}
	} else if contextualFollowUp(state) {
		entities["topic"] = boundedTopic(state.RestoredSessionFocus.CurrentEntities["topic"])
	}
	return entities
}

// A model fallback for an unresolved reference needs a question, not a claim
// that the campus request is out of scope. This never resolves the referent or
// raises confidence; existing required-slot handling stops expensive nodes.
func clarifyUnresolvedReference(request Request, focus session.Focus, available bool, proposal IntentProposal) IntentProposal {
	if proposal.Type != IntentFallback && proposal.Type != IntentClarificationResponse && proposal.Type != IntentKnowledgeQuery {
		return proposal
	}
	state := CampusGraphState{RawQuery: request.RawQuery, Principal: request.Principal, RestoredSessionFocus: focus, SessionFocusAvailable: available}
	if contextualFollowUp(state) || focus.PendingClarification != "" || len(detectCampusDepartments(request.RawQuery)) > 0 || request.StructuredInput.Slots["topic"] != "" {
		return proposal
	}
	if !unresolvedReference.MatchString(request.RawQuery) {
		return proposal
	}
	proposal.Type = IntentKnowledgeQuery
	proposal.RequiredSlots = uniqueStrings(append(proposal.RequiredSlots, "topic"))
	proposal.Slots = cloneStrings(proposal.Slots)
	delete(proposal.Slots, "topic")
	proposal.ReasonCode = "unresolved_conversation_reference"
	return proposal
}

// A clarification response requires an actual pending question. When the
// reference already has a permitted topic, keep the model's confidence and
// other required slots while reconciling this contradictory classification.
func reconcileFollowUpIntent(request Request, focus session.Focus, available bool, proposal IntentProposal) IntentProposal {
	if proposal.Type != IntentClarificationResponse || focus.PendingClarification != "" {
		return proposal
	}
	state := CampusGraphState{RawQuery: request.RawQuery, Principal: request.Principal, RestoredSessionFocus: focus, SessionFocusAvailable: available}
	if !contextualFollowUp(state) || len(request.StructuredInput.RequestedDepartments) > 0 || request.StructuredInput.Slots["topic"] != "" {
		return proposal
	}
	departmentID := permittedFocusDepartments(focus, request.Principal)[0]
	for _, id := range proposal.Entities.Departments {
		if id != departmentID {
			return proposal
		}
	}
	proposal.Type = IntentKnowledgeQuery
	proposal.ReasonCode = "resolved_conversation_reference"
	proposal.Slots = cloneStrings(proposal.Slots)
	proposal.Slots["topic"] = boundedTopic(focus.CurrentEntities["topic"])
	return proposal
}
