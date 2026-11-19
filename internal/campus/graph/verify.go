package campusgraph

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cloudwego/eino/compose"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"go.opentelemetry.io/otel/attribute"
)

const (
	issueSynthesisUnavailable = "SYNTHESIS_UNAVAILABLE"
	issueFakeCitation         = "CITATION_NOT_ALLOWED"
	issueDuplicateCitation    = "CITATION_DUPLICATE"
	issueMissingCitation      = "FACTUAL_CLAIM_WITHOUT_EVIDENCE"
	issueUndeclaredCitation   = "CLAIM_CITATION_NOT_DECLARED"
	issueRequirementMismatch  = "FACT_SUPPORT_REQUIREMENT_MISMATCH"
	issueScopeDenied          = "EVIDENCE_SCOPE_DENIED"
	issueCoverageMissing      = "REQUIRED_COVERAGE_MISSING"
	issueSemanticUnsupported  = "SEMANTIC_SUPPORT_UNSUPPORTED"
	issueSemanticUncertain    = "SEMANTIC_SUPPORT_UNCERTAIN"
	issueEvidenceConflict     = "EVIDENCE_CONFLICT"
	issueEmptyDraft           = "EMPTY_ANSWER_DRAFT"
)

func (r *Runtime) verifyNode(ctx context.Context, _ nodeSignal) (nodeSignal, error) {
	started := time.Now()
	result, err := r.verifyCurrentState(ctx)
	if err != nil {
		return nodeSignal{}, err
	}
	metrics.ObserveCampusGlobalNode("verify", string(result.Outcome), time.Since(started))
	metrics.ObserveCampusGlobalVerification(string(result.Outcome), 0)
	return nodeSignal{}, nil
}

func (r *Runtime) verifyCurrentState(ctx context.Context) (VerificationResult, error) {
	started := time.Now()
	ctx, span := observability.StartSpan(ctx, "campus.global.verify")
	defer span.End()
	var snapshot verificationSnapshot
	if err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		snapshot = snapshotVerification(state)
		return nil
	}); err != nil {
		return VerificationResult{}, err
	}
	var lookupOnly bool
	var businessTasks []department.DepartmentTask
	var businessResults []department.DepartmentResult
	if err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		lookupOnly = refundLookupOnly(*state)
		businessTasks = cloneTasks(state.DepartmentTasks)
		businessResults = append([]department.DepartmentResult(nil), state.DepartmentResults...)
		return nil
	}); err != nil {
		return VerificationResult{}, err
	}
	var result VerificationResult
	if lookupOnly {
		result = VerificationResult{Outcome: VerificationPass, Passed: true, Score: 1}
	} else {
		child, cancel := r.nodeContext(ctx, 0.04, 3*time.Second)
		result = r.verifySnapshot(child, snapshot)
		cancel()
	}
	for _, task := range businessTasks {
		if task.OperationID() == department.SearchPolicy {
			continue
		}
		confirmed := false
		for _, output := range businessResults {
			if department.ValidateBusinessResult(task, output, time.Now().UTC()) {
				confirmed = true
			}
		}
		if !confirmed {
			result.Passed = false
			if result.Outcome == VerificationPass {
				result.Outcome = VerificationLimited
			}
			result.Issues = append(result.Issues, blockingIssue("BUSINESS_RESULT_UNVERIFIED", "business lookup could not be verified", "", ""))
		}
	}
	span.SetAttributes(attribute.String("outcome", string(result.Outcome)), attribute.Int("issue_count", len(result.Issues)))
	if err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		state.Verification = result
		state.TraceMetadata.Verification = result
		state.TraceMetadata.Retry = state.RetryState
		state.TraceMetadata.Events = append(state.TraceMetadata.Events,
			TraceEvent{Node: "verify", Outcome: string(result.Outcome), Duration: time.Since(started),
				Attributes: map[string]string{"issue_count": fmt.Sprint(len(result.Issues))}})
		r.recordBusinessEvent(ctx, state, BusinessTraceEvent{Type: EventVerifyCompleted, Timestamp: r.now(),
			Outcome: string(result.Outcome), Payload: result})
		return nil
	}); err != nil {
		return VerificationResult{}, err
	}
	return result, nil
}

type verificationSnapshot struct {
	draft            AnswerDraft
	allowlist        evidence.CitationAllowlist
	coverage         evidence.CoverageReport
	routeDepartments []fact.DepartmentID
	retry            RetryState
	synthesisFailure string
	highRisk         bool
}

func snapshotVerification(state *CampusGraphState) verificationSnapshot {
	departments := []fact.DepartmentID{}
	if state.Route != nil {
		departments = append(departments, state.Route.DepartmentIDs...)
	}
	allowlist := make(evidence.CitationAllowlist, len(state.AggregatedEvidence.CitationAllowlist))
	for id, item := range state.AggregatedEvidence.CitationAllowlist {
		allowlist[id] = item
	}
	return verificationSnapshot{draft: state.AnswerDraft, allowlist: allowlist, coverage: state.Coverage,
		routeDepartments: departments, retry: state.RetryState, synthesisFailure: state.SynthesisFailure,
		highRisk: state.StructuredInput.HighRisk}
}

func (r *Runtime) verifySnapshot(ctx context.Context, snapshot verificationSnapshot) VerificationResult {
	result := VerificationResult{Issues: []VerificationIssue{}, SupportedClaims: []string{}, UnsupportedClaims: []string{}}
	if snapshot.synthesisFailure != "" {
		result.Issues = append(result.Issues, blockingIssue(issueSynthesisUnavailable, "answer generation provider was unavailable", "", ""))
	}
	if snapshot.coverage.Complete && strings.TrimSpace(snapshot.draft.AnswerText) == "" && len(snapshot.draft.Claims) == 0 {
		result.Issues = append(result.Issues, blockingIssue(issueEmptyDraft, "answer draft has no content or structured claims", "", ""))
	}
	usedValidation := evidence.ValidateCitations(snapshot.draft.UsedEvidenceIDs, snapshot.allowlist)
	for _, id := range usedValidation.Invalid {
		result.Issues = append(result.Issues, blockingIssue(issueFakeCitation, "citation is not in the governed allowlist", "", id))
	}
	for _, id := range usedValidation.Duplicates {
		result.Issues = append(result.Issues, blockingIssue(issueDuplicateCitation, "citation was repeated", "", id))
	}
	declared := make(map[evidence.EvidenceID]struct{}, len(snapshot.draft.UsedEvidenceIDs))
	for _, id := range snapshot.draft.UsedEvidenceIDs {
		declared[id] = struct{}{}
	}
	allowedDepartments := make(map[fact.DepartmentID]struct{}, len(snapshot.routeDepartments))
	for _, departmentID := range snapshot.routeDepartments {
		allowedDepartments[departmentID] = struct{}{}
	}
	for _, claim := range snapshot.draft.Claims {
		claimSupported := true
		if claim.Type == ClaimFactual && len(claim.EvidenceIDs) == 0 {
			result.Issues = append(result.Issues, blockingIssue(issueMissingCitation, "factual claim has no evidence", claim.ClaimID, ""))
			claimSupported = false
		}
		claimEvidence := make([]evidence.GovernedEvidence, 0, len(claim.EvidenceIDs))
		claimValidation := evidence.ValidateCitations(claim.EvidenceIDs, snapshot.allowlist)
		for _, id := range claimValidation.Duplicates {
			result.Issues = append(result.Issues, blockingIssue(issueDuplicateCitation, "claim citation was repeated", claim.ClaimID, id))
			claimSupported = false
		}
		for _, id := range claim.EvidenceIDs {
			item, allowed := snapshot.allowlist[id]
			if !allowed {
				result.Issues = append(result.Issues, blockingIssue(issueFakeCitation, "claim citation is not in the governed allowlist", claim.ClaimID, id))
				claimSupported = false
				continue
			}
			if _, ok := declared[id]; !ok {
				result.Issues = append(result.Issues, blockingIssue(issueUndeclaredCitation, "claim citation is absent from used_evidence_ids", claim.ClaimID, id))
				claimSupported = false
			}
			if _, ok := allowedDepartments[item.DepartmentID]; !ok {
				result.Issues = append(result.Issues, blockingIssue(issueScopeDenied, "claim evidence is outside the current route scope", claim.ClaimID, id))
				claimSupported = false
			}
			claimEvidence = append(claimEvidence, item)
		}
		for _, requirementKey := range claim.RequirementKeys {
			if !evidenceCovers(claimEvidence, requirementKey) {
				result.Issues = append(result.Issues, blockingIssue(issueRequirementMismatch,
					"claim evidence does not cover its declared requirement", claim.ClaimID, ""))
				claimSupported = false
			}
		}
		if claim.Type == ClaimFactual && len(claim.RequirementKeys) == 0 {
			result.Issues = append(result.Issues, blockingIssue(issueRequirementMismatch,
				"factual claim is not associated with a coverage requirement", claim.ClaimID, ""))
			claimSupported = false
		}
		if claimSupported && claim.Type == ClaimFactual && r.judge != nil {
			support, err := r.judge.Judge(ctx, claim, claimEvidence)
			if err != nil || support == SemanticUncertain {
				result.Issues = append(result.Issues, blockingIssue(issueSemanticUncertain, "semantic support is uncertain", claim.ClaimID, ""))
				claimSupported = false
			} else if support == SemanticUnsupported {
				result.Issues = append(result.Issues, blockingIssue(issueSemanticUnsupported, "claim is not supported by cited evidence", claim.ClaimID, ""))
				claimSupported = false
			}
		}
		if claimSupported {
			result.SupportedClaims = append(result.SupportedClaims, claim.ClaimID)
		} else {
			result.UnsupportedClaims = append(result.UnsupportedClaims, claim.ClaimID)
		}
	}
	if !snapshot.coverage.Complete {
		result.Issues = append(result.Issues, blockingIssue(issueCoverageMissing,
			"one or more required facts are not covered", "", ""))
	}
	if conflict := evidenceConflict(snapshot.allowlist); conflict != "" {
		result.Issues = append(result.Issues, blockingIssue(issueEvidenceConflict, conflict, "", ""))
	}
	result.Score = verificationScore(result.Issues)
	result.Outcome, result.RetryReason = r.verificationOutcome(snapshot, result.Issues)
	result.Passed = result.Outcome == VerificationPass
	return result
}

func (r *Runtime) verificationOutcome(snapshot verificationSnapshot, issues []VerificationIssue) (VerificationOutcome, string) {
	if len(issues) == 0 && snapshot.coverage.Complete {
		return VerificationPass, ""
	}
	if hasIssue(issues, issueEvidenceConflict) && r.config.VerificationPolicy.HITLOnConflict {
		return VerificationHITL, "evidence_conflict"
	}
	if hasIssue(issues, issueSemanticUncertain) && r.config.VerificationPolicy.HITLOnSemanticUncertain {
		return VerificationHITL, "semantic_support_uncertain"
	}
	if hasIssue(issues, issueCoverageMissing) && !hasAnyIssue(issues, issueFakeCitation, issueMissingCitation,
		issueUndeclaredCitation, issueRequirementMismatch, issueScopeDenied, issueSynthesisUnavailable,
		issueSemanticUnsupported, issueSemanticUncertain) {
		if snapshot.highRisk && r.config.VerificationPolicy.HITLOnHighRiskMissing {
			return VerificationHITL, "high_risk_coverage_missing"
		}
		return VerificationLimited, "coverage_missing"
	}
	if snapshot.retry.SynthesisRetries < r.config.RetryBudget.MaxSynthesisRetries {
		return VerificationRetry, firstRetryReason(issues)
	}
	if snapshot.highRisk || snapshot.retry.SynthesisRetries > 0 {
		return VerificationHITL, "automatic_verification_exhausted"
	}
	return VerificationFail, "verification_failed"
}

func (r *Runtime) retrySynthesisNode(ctx context.Context, _ nodeSignal) (nodeSignal, error) {
	for {
		var retry RetryState
		var outcome VerificationOutcome
		if err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
			retry, outcome = state.RetryState, state.Verification.Outcome
			return nil
		}); err != nil {
			return nodeSignal{}, err
		}
		if outcome != VerificationRetry || retry.SynthesisRetries >= r.config.RetryBudget.MaxSynthesisRetries {
			break
		}
		input, err := synthesisInput(ctx)
		if err != nil {
			return nodeSignal{}, err
		}
		started := time.Now()
		generator, err := r.replaySynthesisModel(ctx)
		if err != nil {
			return nodeSignal{}, err
		}
		child, cancel := r.nodeContext(ctx, 0.16, 7*time.Second)
		draft, generateErr := generator.Generate(child, input)
		cancel()
		failure := ""
		if generateErr != nil {
			if ctx.Err() != nil {
				return nodeSignal{}, ctx.Err()
			}
			failure = "synthesis_provider_failure"
			draft = AnswerDraft{MissingRequirements: append([]string(nil), input.Context.Coverage.Missing...)}
		} else {
			draft = normalizeDraft(draft, input.Context.Coverage.Missing)
		}
		if err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
			state.RetryState.SynthesisRetries++
			state.RetryState.LastReason = state.Verification.RetryReason
			state.AnswerDraft, state.SynthesisFailure = draft, failure
			state.TraceMetadata.SynthesisCalls++
			state.TraceMetadata.Retry = state.RetryState
			state.TraceMetadata.Events = append(state.TraceMetadata.Events,
				TraceEvent{Node: "retry_synthesis", Outcome: map[bool]string{true: "error", false: "success"}[generateErr != nil],
					Duration: time.Since(started), Attributes: map[string]string{"retry": fmt.Sprint(state.RetryState.SynthesisRetries)}})
			r.recordBusinessEvent(ctx, state, BusinessTraceEvent{Type: EventSynthesisCompleted, Timestamp: r.now(),
				Outcome: map[bool]string{true: "error", false: "retry_success"}[generateErr != nil],
				Payload: synthesisEventPayload(draft, failure != "")})
			return nil
		}); err != nil {
			return nodeSignal{}, err
		}
		result, err := r.verifyCurrentState(ctx)
		if err != nil {
			return nodeSignal{}, err
		}
		metrics.ObserveCampusGlobalVerification(string(result.Outcome), retry.SynthesisRetries+1)
	}
	return nodeSignal{}, nil
}

func evidenceCovers(values []evidence.GovernedEvidence, key string) bool {
	for _, item := range values {
		for _, itemKey := range item.RequirementKeys {
			if itemKey == key {
				return true
			}
		}
	}
	return false
}

func evidenceConflict(allowlist evidence.CitationAllowlist) string {
	stances := map[string]string{}
	ids := make([]evidence.EvidenceID, 0, len(allowlist))
	for id := range allowlist {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		item := allowlist[id]
		group, _ := item.Metadata["conflict_group"].(string)
		stance, _ := item.Metadata["stance"].(string)
		group, stance = strings.TrimSpace(group), strings.TrimSpace(stance)
		if group == "" || stance == "" {
			continue
		}
		if previous, exists := stances[group]; exists && previous != stance {
			return "governed evidence contains conflicting positions for " + group
		}
		stances[group] = stance
	}
	return ""
}

func blockingIssue(code, message, claimID string, evidenceID evidence.EvidenceID) VerificationIssue {
	return VerificationIssue{Code: code, Message: message, ClaimID: claimID, EvidenceID: evidenceID, Blocking: true}
}

func hasIssue(issues []VerificationIssue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

func hasAnyIssue(issues []VerificationIssue, codes ...string) bool {
	for _, code := range codes {
		if hasIssue(issues, code) {
			return true
		}
	}
	return false
}

func firstRetryReason(issues []VerificationIssue) string {
	if len(issues) == 0 {
		return "verification_failed"
	}
	return strings.ToLower(issues[0].Code)
}

func verificationScore(issues []VerificationIssue) float64 {
	score := 1 - float64(len(issues))*.15
	if score < 0 {
		return 0
	}
	return score
}
