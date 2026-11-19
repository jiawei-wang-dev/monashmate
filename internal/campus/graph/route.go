package campusgraph

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cloudwego/eino/compose"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"go.opentelemetry.io/otel/attribute"
)

func (r *Runtime) routeNode(ctx context.Context, _ nodeSignal) (nodeSignal, error) {
	started := time.Now()
	outcome := "fallback"
	ctx, span := observability.StartSpan(ctx, "campus.global.route")
	defer func() {
		metrics.ObserveCampusGlobalNode("route", outcome, time.Since(started))
		span.SetAttributes(attribute.String("outcome", outcome))
		span.End()
	}()
	var snapshot CampusGraphState
	if err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		snapshot = routeSnapshot(state)
		return nil
	}); err != nil {
		return nodeSignal{}, err
	}
	proposal := explicitRouteProposal(snapshot.StructuredInput.RequestedDepartments)
	if len(proposal.Departments) == 0 {
		if ids := refundWorkflowDepartments(snapshot.RawQuery); len(ids) > 0 {
			proposal = explicitRouteProposal(ids)
		}
	}
	if len(proposal.Departments) == 0 {
		proposal = followUpRoute(snapshot)
	}
	if len(proposal.Departments) == 0 && r.config.PreferCorroboratedTopicRoute &&
		snapshot.ExecutionMode == ExecutionModeOnline {
		proposal = corroboratedKnowledgeRoute(snapshot.RawQuery, snapshot.Intent)
	}
	if len(proposal.Departments) == 0 {
		var err error
		proposal, err = r.routeModel.Plan(ctx, RouteModelInput{Query: snapshot.RawQuery, Intent: snapshot.Intent,
			Structured: snapshot.StructuredInput, Departments: fact.FrozenDepartments()})
		if err != nil {
			// Routing is a bounded policy decision, not answer generation. If the
			// provider returns malformed JSON after intent extraction succeeded,
			// reuse the deterministic department policy and still apply every
			// authorization/scope check below. This avoids turning a valid campus
			// question into an empty answer without weakening access control.
			proposal, _ = (DeterministicModels{}).Plan(ctx, RouteModelInput{Query: snapshot.RawQuery,
				Intent: snapshot.Intent, Structured: snapshot.StructuredInput, Departments: fact.FrozenDepartments()})
			proposal.Reasons = append(proposal.Reasons, "route_model_unavailable", "deterministic_policy_fallback")
		}
	}
	if refundStatusRequested(snapshot.RawQuery) {
		proposal.Departments = uniqueDepartments(append(proposal.Departments, fact.DepartmentCWC))
		proposal.Requirements = ensureRequestedDepartmentRequirements(proposal.Requirements, proposal.Departments)
	}
	requirements := mergeRequirementTemplate(snapshot.Intent, proposal.Requirements)
	requirements = ensureRequestedDepartmentRequirements(requirements, snapshot.StructuredInput.RequestedDepartments)
	route, tasks, skills := r.validateAndBuildRoute(snapshot, proposal, requirements)
	requirements = requirementsForAcceptedRoute(requirements, route.DepartmentIDs)
	if len(tasks) == 0 {
		snapshot.Intent.Decision = DecisionFallback
		snapshot.Intent.ReasonCode = "no_legal_department_route"
	} else {
		outcome = "proceed"
	}
	span.SetAttributes(attribute.Int("department_count", len(tasks)),
		attribute.Int("requirement_count", len(requirements)))
	return nodeSignal{}, compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		state.Intent = snapshot.Intent
		state.DepartmentTasks = tasks
		state.CoverageRequirements = requirements
		state.CoverageRequirements = policyRequirementsForTasks(*state)
		state.ResolvedSkills = skills
		state.Route = &route
		state.TraceMetadata.IntentOutcome = string(state.Intent.Decision)
		state.TraceMetadata.Route = state.Route
		state.TraceMetadata.Requirements = append([]evidence.CoverageRequirement(nil), requirements...)
		state.TraceMetadata.Events = append(state.TraceMetadata.Events,
			TraceEvent{Node: "route", Outcome: outcome, Duration: time.Since(started),
				Attributes: map[string]string{"department_count": fmt.Sprint(len(tasks)), "requirement_count": fmt.Sprint(len(requirements))}})
		r.recordBusinessEvent(ctx, state, BusinessTraceEvent{Type: EventRouteCompleted, Timestamp: r.now(), Outcome: outcome,
			Payload: RouteEventPayload{Route: state.Route, Requirements: append([]evidence.CoverageRequirement(nil), requirements...)}})
		return nil
	})
}

func corroboratedKnowledgeRoute(query string, intent IntentResult) RouteProposal {
	if (intent.Type != IntentKnowledgeQuery && intent.Type != IntentMultiDepartmentQuery) || intent.Decision != DecisionProceed || intent.Confidence < 0.75 {
		return RouteProposal{}
	}
	topics := detectCampusDepartments(query)
	if len(topics) == 0 || len(topics) != len(uniqueDepartments(intent.Entities.Departments)) {
		return RouteProposal{}
	}
	for _, id := range topics {
		if !containsDepartment(intent.Entities.Departments, id) {
			return RouteProposal{}
		}
	}
	if len(topics) > 1 && !englishMultipleTopics.MatchString(query) {
		return RouteProposal{}
	}
	return RouteProposal{Departments: topics, Confidence: intent.Confidence,
		Requirements: ensureRequestedDepartmentRequirements(nil, topics),
		Reasons:      []string{"department_topics_and_intent_agree"}}
}

// explicitRouteProposal avoids a redundant semantic-planning call when the
// trusted request contract already supplies the exact department set. It does
// not authorize those departments: validateAndBuildRoute still applies the
// knowledge permission, principal scope, requested scope, and department
// configuration checks before creating any task.
func explicitRouteProposal(requested []fact.DepartmentID) RouteProposal {
	departments := uniqueDepartments(requested)
	if len(departments) == 0 {
		return RouteProposal{}
	}
	return RouteProposal{
		Departments: departments,
		Confidence:  1,
		Reasons:     []string{"explicit_requested_departments"},
	}
}

// ensureRequestedDepartmentRequirements makes explicit caller routing input a
// deterministic candidate without granting access. The normal permission,
// principal-scope and department-config checks still decide whether it is
// accepted. A model may enrich coverage, but cannot silently drop or replace an
// explicitly requested department.
func ensureRequestedDepartmentRequirements(
	requirements []evidence.CoverageRequirement,
	requested []fact.DepartmentID,
) []evidence.CoverageRequirement {
	result := append([]evidence.CoverageRequirement(nil), requirements...)
	covered := make(map[fact.DepartmentID]struct{}, len(requirements))
	for _, requirement := range requirements {
		if requirement.DepartmentID != "" {
			covered[requirement.DepartmentID] = struct{}{}
		}
	}
	for _, departmentID := range uniqueDepartments(requested) {
		if _, exists := covered[departmentID]; exists {
			continue
		}
		result = append(result, evidence.CoverageRequirement{
			Key:          "answer_" + string(departmentID),
			Description:  "authoritative answer from explicitly requested department",
			Required:     true,
			DepartmentID: departmentID,
		})
		covered[departmentID] = struct{}{}
	}
	return result
}

// requirementsForAcceptedRoute keeps coverage aligned with the authorization-
// checked route. Model-proposed departments that were rejected must not leave
// impossible evidence obligations behind, while route-wide requirements still
// apply to every accepted department.
func requirementsForAcceptedRoute(
	requirements []evidence.CoverageRequirement,
	accepted []fact.DepartmentID,
) []evidence.CoverageRequirement {
	acceptedSet := make(map[fact.DepartmentID]struct{}, len(accepted))
	for _, departmentID := range accepted {
		acceptedSet[departmentID] = struct{}{}
	}
	result := make([]evidence.CoverageRequirement, 0, len(requirements))
	for _, requirement := range requirements {
		if requirement.DepartmentID == "" {
			result = append(result, requirement)
			continue
		}
		if _, ok := acceptedSet[requirement.DepartmentID]; ok {
			result = append(result, requirement)
		}
	}
	return result
}

func routeSnapshot(state *CampusGraphState) CampusGraphState {
	return CampusGraphState{RequestID: state.RequestID, SessionID: state.SessionID, Principal: state.Principal,
		RawQuery: state.RawQuery, StructuredInput: cloneStructured(state.StructuredInput), Intent: state.Intent,
		Slots: cloneStrings(state.Slots), AsOf: state.AsOf, ExecutionMode: state.ExecutionMode,
		BusinessTraceID: state.BusinessTraceID, RestoredSessionFocus: state.RestoredSessionFocus, SessionFocusAvailable: state.SessionFocusAvailable}
}

func mergeRequirementTemplate(intent IntentResult, proposed []evidence.CoverageRequirement) []evidence.CoverageRequirement {
	templates := []evidence.CoverageRequirement{}
	if intent.Action == "withdrawal_refund" || intent.Domain == "withdrawal_refund" {
		templates = []evidence.CoverageRequirement{
			{Key: "withdraw_eligibility", Description: "withdrawal eligibility", Required: true, DepartmentID: fact.DepartmentJWC},
			{Key: "refund_policy", Description: "refund policy", Required: true, DepartmentID: fact.DepartmentCWC},
		}
	}
	byKey := make(map[string]evidence.CoverageRequirement, len(templates)+len(proposed))
	order := make([]string, 0, len(templates)+len(proposed))
	for _, requirement := range append(append([]evidence.CoverageRequirement(nil), templates...), proposed...) {
		requirement.Key = strings.TrimSpace(requirement.Key)
		requirement.Description = strings.TrimSpace(requirement.Description)
		if requirement.Key == "" {
			continue
		}
		current, exists := byKey[requirement.Key]
		if !exists {
			order = append(order, requirement.Key)
			byKey[requirement.Key] = requirement
			continue
		}
		// A model may enrich a template, but never weaken or move a fixed required fact.
		if current.Required {
			requirement.Required = true
		}
		if current.DepartmentID != "" {
			requirement.DepartmentID = current.DepartmentID
		}
		if requirement.Description == "" {
			requirement.Description = current.Description
		}
		byKey[requirement.Key] = requirement
	}
	result := make([]evidence.CoverageRequirement, 0, len(order))
	for _, key := range order {
		result = append(result, byKey[key])
	}
	return result
}

func (r *Runtime) validateAndBuildRoute(
	state CampusGraphState,
	proposal RouteProposal,
	requirements []evidence.CoverageRequirement,
) (RouteResult, []department.DepartmentTask, []string) {
	frozen := make(map[fact.DepartmentID]fact.Department)
	for _, item := range fact.FrozenDepartments() {
		frozen[item.ID] = item
	}
	requested := make(map[fact.DepartmentID]struct{}, len(state.StructuredInput.RequestedDepartments))
	for _, departmentID := range state.StructuredInput.RequestedDepartments {
		requested[departmentID] = struct{}{}
	}
	candidates := append([]fact.DepartmentID(nil), proposal.Departments...)
	for _, requirement := range requirements {
		if requirement.DepartmentID != "" {
			candidates = append(candidates, requirement.DepartmentID)
		}
	}
	candidates = uniqueDepartments(candidates)
	matchedBy := "semantic_route_with_policy_validation"
	for _, reason := range proposal.Reasons {
		if reason == "explicit_requested_departments" {
			matchedBy = "explicit_route_with_policy_validation"
			break
		}
	}
	route := RouteResult{MatchedBy: matchedBy, Confidence: clampConfidence(proposal.Confidence),
		Reasons: uniqueStrings(proposal.Reasons)}
	configs := make(map[fact.DepartmentID]department.DepartmentConfig)
	for _, departmentID := range candidates {
		item, exists := frozen[departmentID]
		switch {
		case !exists:
			route.Rejected = append(route.Rejected, RouteRejection{DepartmentID: departmentID, Reason: "unknown_department"})
			continue
		case !auth.HasPermission(state.Principal, auth.PermissionReadCampusKnowledge):
			route.Rejected = append(route.Rejected, RouteRejection{DepartmentID: departmentID, Reason: "knowledge_permission_denied"})
			continue
		case !state.Principal.DepartmentScope.Contains(departmentID):
			route.Rejected = append(route.Rejected, RouteRejection{DepartmentID: departmentID, Reason: "principal_scope_denied"})
			continue
		}
		if len(requested) > 0 {
			if _, allowed := requested[departmentID]; !allowed {
				route.Rejected = append(route.Rejected, RouteRejection{DepartmentID: departmentID, Reason: "requested_scope_denied"})
				continue
			}
		}
		config, err := r.configs.Resolve(departmentID)
		if err != nil || !containsDepartment(config.AllowedScope, departmentID) {
			route.Rejected = append(route.Rejected, RouteRejection{DepartmentID: departmentID, Reason: "department_config_denied"})
			continue
		}
		configs[departmentID] = config
		route.DepartmentIDs = append(route.DepartmentIDs, departmentID)
		route.DepartmentNames = append(route.DepartmentNames, item.Name)
	}
	tasks := make([]department.DepartmentTask, 0, len(route.DepartmentIDs))
	skills := []string{}
	traceID := strings.TrimSpace(state.StructuredInput.Metadata["trace_id"])
	if traceID == "" {
		traceID = state.RequestID
	}
	for _, departmentID := range route.DepartmentIDs {
		keys := make([]string, 0, len(requirements))
		for _, requirement := range requirements {
			if requirement.DepartmentID == "" || requirement.DepartmentID == departmentID {
				keys = append(keys, requirement.Key)
			}
		}
		if len(keys) == 0 {
			continue
		}
		config := configs[departmentID]
		tasks = append(tasks, department.DepartmentTask{TaskID: stableTaskID(state.RequestID, departmentID),
			Operation:    plannedOperation(state, route.DepartmentIDs, departmentID),
			DepartmentID: departmentID, UserID: state.Principal.UserID, Principal: state.Principal,
			Query: scopedDepartmentQuery(state, route.DepartmentIDs, departmentID), RequirementKeys: uniqueStrings(keys), StructuredSlots: cloneStrings(state.Slots),
			AllowedDepartments: append([]fact.DepartmentID(nil), route.DepartmentIDs...), AsOf: state.AsOf,
			TraceID: traceID, ExecutionMode: string(state.ExecutionMode),
			Metadata: map[string]any{"intent_type": state.Intent.Type, "action": state.Intent.Action,
				"execution_mode": state.ExecutionMode, "original_query": state.RawQuery}})
		skills = append(skills, config.SkillInstructions...)
	}
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].DepartmentID < tasks[j].DepartmentID })
	return route, tasks, uniqueStrings(skills)
}

func stableTaskID(requestID string, departmentID fact.DepartmentID) string {
	return strings.TrimSpace(requestID) + ":" + string(departmentID)
}

func containsDepartment(values []fact.DepartmentID, expected fact.DepartmentID) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func uniqueDepartments(values []fact.DepartmentID) []fact.DepartmentID {
	seen := map[fact.DepartmentID]struct{}{}
	result := make([]fact.DepartmentID, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(string(value)) == "" {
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

func clampConfidence(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}
