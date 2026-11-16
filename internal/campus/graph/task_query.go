package campusgraph

import (
	"regexp"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

var departmentClauseBoundary = regexp.MustCompile(`(?i)\s+(?:and|also|as well as)\s+|[;；]|以及|同时`)

// Narrow a search only when every original clause can be assigned uniquely to
// an accepted department. Preserve ambiguous/shared context verbatim. Neither
// this function nor a generated search query grants department permissions.
func scopedDepartmentQuery(state CampusGraphState, accepted []fact.DepartmentID, target fact.DepartmentID) string {
	if contextualFollowUp(state) {
		return departmentQuery(state, target)
	}
	if len(accepted) < 2 {
		return state.RawQuery
	}
	clauses := departmentClauseBoundary.Split(state.RawQuery, -1)
	if len(clauses) < 2 {
		return state.RawQuery
	}
	assigned := map[fact.DepartmentID][]string{}
	for _, clause := range clauses {
		trimmed := strings.TrimRight(strings.TrimSpace(clause), "?.!。？！")
		if followUpReference.MatchString(clause) || strings.ContainsAny(trimmed, "?.!。？！") {
			return state.RawQuery
		}
		ids := detectCampusDepartments(clause)
		if len(ids) != 1 || !containsDepartment(accepted, ids[0]) {
			return state.RawQuery
		}
		assigned[ids[0]] = append(assigned[ids[0]], strings.TrimSpace(clause))
	}
	for _, id := range accepted {
		if len(assigned[id]) == 0 {
			return state.RawQuery
		}
	}
	return strings.Join(assigned[target], "; ")
}
