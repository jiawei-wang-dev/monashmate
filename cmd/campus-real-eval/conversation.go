package main

import (
	"fmt"
	"strings"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

// Context setup is evaluation metadata, not a production replay expectation.
type controlledCase struct {
	learning.ReplayCase
	ContextFromCaseID string `json:"context_from_case_id,omitempty"`
}

type completedCase struct {
	output graph.CampusFinalResult
	passed bool
	userID string
}

func replayCases(cases []controlledCase) []learning.ReplayCase {
	result := make([]learning.ReplayCase, 0, len(cases))
	for _, item := range cases {
		result = append(result, item.ReplayCase)
	}
	return result
}

func prepareConversationCase(item controlledCase, completed map[string]completedCase) (learning.ReplayCase, error) {
	result := item.ReplayCase
	if item.ContextFromCaseID == "" {
		return result, nil
	}
	invalid := fmt.Errorf("conversation setup requires a successful unambiguous earlier answer owned by this user")
	previous, ok := completed[item.ContextFromCaseID]
	if !ok || !previous.passed || previous.userID != item.Principal.UserID || item.ContextFromCaseID == item.ID || item.SessionFocus != nil {
		return result, invalid
	}
	output := previous.output
	if output.Outcome != graph.OutcomeAnswered || !output.Verification.Passed || output.IntentType != graph.IntentKnowledgeQuery || len(output.DepartmentIDs) != 1 || len(output.Citations) == 0 {
		return result, invalid
	}
	departmentID := output.DepartmentIDs[0]
	if !item.Principal.DepartmentScope.Contains(departmentID) {
		return result, invalid
	}
	title := ""
	for _, citation := range output.Citations {
		if citation.EvidenceID == "" || citation.DocumentID == "" || strings.TrimSpace(citation.DocumentTitle) == "" || citation.DepartmentID != departmentID {
			return result, invalid
		}
		if title != "" && title != citation.DocumentTitle {
			return result, invalid
		}
		title = citation.DocumentTitle
	}
	runes := []rune(strings.TrimSpace(title))
	if len(runes) > 200 {
		runes = runes[:200]
	}
	focus := session.Empty("replay-"+item.ID, item.Principal.UserID)
	focus.CurrentIntent = string(output.IntentType)
	focus.CurrentDepartmentScope = append(focus.CurrentDepartmentScope, departmentID)
	focus.CurrentEntities["topic"] = string(runes)
	result.SessionFocus = &focus
	return result, nil
}
