package campusgraph

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

var refundStatusQuestion = regexp.MustCompile(`(?i)^(?:(?:what is|what's|check|show me|can you check) (?:the status of my refund|my refund status)|(?:has my refund (?:been paid|arrived)|where is my refund|did my refund arrive)|(?:我的退款(?:到账了吗|到哪了)|查询我的退款状态))[?？.!。]*$`)

func refundStatusRequested(query string) bool {
	for _, clause := range departmentClauseBoundary.Split(query, -1) {
		if refundStatusQuestion.MatchString(strings.TrimSpace(clause)) {
			return true
		}
	}
	return false
}

// Only use a deterministic route when every clause has a unique department.
func refundWorkflowDepartments(query string) []fact.DepartmentID {
	if !refundStatusRequested(query) {
		return nil
	}
	var departments []fact.DepartmentID
	for _, clause := range departmentClauseBoundary.Split(query, -1) {
		ids := detectCampusDepartments(clause)
		if len(ids) != 1 || containsDepartment(departments, ids[0]) {
			return nil
		}
		departments = append(departments, ids[0])
	}
	return departments
}

func policyRequirementsForTasks(state CampusGraphState) []evidence.CoverageRequirement {
	var result []evidence.CoverageRequirement
	for _, requirement := range state.CoverageRequirements {
		lookup := false
		for _, task := range state.DepartmentTasks {
			if task.OperationID() == department.GetMyRefundStatus && requirement.DepartmentID == task.DepartmentID {
				lookup = true
			}
		}
		if !lookup {
			result = append(result, requirement)
		}
	}
	return result
}

func refundLookupOnly(state CampusGraphState) bool {
	return len(state.DepartmentTasks) == 1 && state.DepartmentTasks[0].OperationID() == department.GetMyRefundStatus
}

const refundStatusUnavailable = "I could not confirm your refund status. Check your student account or contact Student Finance."

func markRefundUnavailable(result *CampusFinalResult) {
	result.Outcome = OutcomeLimited
	result.Verification.Outcome = VerificationLimited
	result.Verification.Passed = false
	result.Verification.Issues = append(result.Verification.Issues, blockingIssue("REFUND_STATUS_UNAVAILABLE", "refund status could not be confirmed", "", ""))
}

func renderRefundStatus(state CampusGraphState, result *CampusFinalResult) {
	for _, task := range state.DepartmentTasks {
		if task.OperationID() != department.GetMyRefundStatus || task.DepartmentID != fact.DepartmentCWC {
			continue
		}
		message := refundStatusUnavailable
		confirmed := false
		for _, dept := range state.DepartmentResults {
			if !department.ValidateBusinessResult(task, dept, time.Now().UTC()) {
				continue
			}
			switch dept.Business.Status {
			case "pending", "processing", "paid", "declined":
				message = "Your latest refund status in the Student Finance system is **" + dept.Business.Status + "**."
				confirmed = true
				if demo := dept.Business.Demo; demo != nil {
					message = fmt.Sprintf("**DEMO DATA — fictional Monash Australia refund.**\n\nReference: %s\nAmount: **AUD $%d.%02d**\nStatus: **%s**\nScenario: %s\n\nThis is a local preview record, not a real Monash payment or eligibility decision.\n\n[Monash refund information](%s)", demo.Reference, demo.AmountMinor/100, demo.AmountMinor%100, dept.Business.Status, demo.Scenario, demo.SourceURL)
				}
			}
		}
		if refundLookupOnly(state) {
			result.Answer = message
			if confirmed {
				result.Outcome = OutcomeAnswered
				result.Verification = VerificationResult{Outcome: VerificationPass, Passed: true, Score: 1}
			}
		} else {
			result.Answer = strings.TrimSpace(result.Answer + "\n\n" + message)
		}
		if !confirmed && (refundLookupOnly(state) || result.Outcome == OutcomeAnswered) {
			markRefundUnavailable(result)
		}
		return
	}
	if result.Outcome == OutcomeAnswered && refundStatusRequested(state.RawQuery) {
		result.Answer = strings.TrimSpace(result.Answer + "\n\n" + refundStatusUnavailable)
		markRefundUnavailable(result)
	}
}

func plannedOperation(state CampusGraphState, accepted []fact.DepartmentID, id fact.DepartmentID) department.Operation {
	if id == fact.DepartmentCWC && refundStatusQuestion.MatchString(strings.TrimSpace(scopedDepartmentQuery(state, accepted, id))) {
		return department.GetMyRefundStatus
	}
	return department.SearchPolicy
}
