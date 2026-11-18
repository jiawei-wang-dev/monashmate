package campusgraph

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/compose"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
	sharedevidence "github.com/jiawei-wang-dev/WatchOps-Lite/internal/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"go.opentelemetry.io/otel/attribute"
)

func (r *Runtime) finalizeNode(ctx context.Context, _ nodeSignal) (CampusFinalResult, error) {
	started := time.Now()
	ctx, span := observability.StartSpan(ctx, "campus.global.finalize")
	var state CampusGraphState
	if err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, source *CampusGraphState) error {
		state = finalizeSnapshot(source)
		return nil
	}); err != nil {
		span.End()
		return CampusFinalResult{}, err
	}
	result := buildFinalResult(state)
	result.TraceID, result.ResponseID = state.BusinessTraceID, state.ResponseID
	if state.ExecutionMode != ExecutionModeReplay && r.sessions != nil {
		pending := ""
		if state.Clarification != nil {
			pending = state.Clarification.Question
		}
		intentValue := string(state.Intent.Type)
		patch := session.Patch{CurrentIntent: &intentValue, Slots: cloneStrings(state.Slots),
			PendingClarification: &pending, ActiveRequirementKeys: requirementKeys(state.CoverageRequirements),
			CurrentEntities: sessionEntities(state, result)}
		if state.Route != nil {
			patch.CurrentDepartmentScope = append([]fact.DepartmentID(nil), state.Route.DepartmentIDs...)
		}
		if _, err := r.sessions.Merge(ctx, state.SessionID, state.Principal.UserID, session.Patch{}, patch); err != nil {
			state.DegradedFlags.SessionUnavailable = true
			state.DegradedFlags.Reasons = appendUnique(state.DegradedFlags.Reasons, "session_update_failed")
		}
	}
	if state.ExecutionMode != ExecutionModeReplay && r.episodic != nil &&
		(result.Outcome == OutcomeAnswered || result.Outcome == OutcomeLimited) {
		if err := r.episodic.Append(ctx, state.Principal, result); err != nil {
			state.DegradedFlags.Reasons = appendUnique(state.DegradedFlags.Reasons, "episodic_update_failed")
		}
	}
	result.Trace.Degraded = state.DegradedFlags
	result.Trace.FinalOutcome = result.Outcome
	result.Trace.Events = append(result.Trace.Events,
		TraceEvent{Node: "finalize", Outcome: string(result.Outcome), Duration: time.Since(started)})
	finalPayload := FinalizeEventPayload{Outcome: result.Outcome, DisplayMapping: map[string]evidence.EvidenceID{},
		EvidenceIDs: make([]evidence.EvidenceID, 0, len(result.Citations))}
	for _, citation := range result.Citations {
		finalPayload.DisplayMapping[citation.DisplayID] = citation.EvidenceID
		finalPayload.EvidenceIDs = append(finalPayload.EvidenceIDs, citation.EvidenceID)
	}
	r.recordBusinessEvent(ctx, &state, BusinessTraceEvent{Type: EventFinalizeCompleted, Timestamp: r.now(),
		Outcome: string(result.Outcome), Payload: finalPayload})
	result.Trace.Degraded = state.DegradedFlags
	if state.BusinessTraceID != "" && r.config.BusinessTrace != nil {
		completion := BusinessTraceCompletion{CompletedAt: r.now(), Outcome: result.Outcome,
			Status:   traceCompletionStatus(result.Outcome, nil),
			Snapshot: buildBusinessSnapshot(state, result, r.now().Sub(state.StartedAt), r.config.StrategyVersions)}
		completionContext, completionCancel := context.WithTimeout(context.Background(), 2*time.Second)
		completionErr := r.config.BusinessTrace.Complete(completionContext, state.BusinessTraceID, completion)
		completionCancel()
		metrics.ObserveCampusBusinessTraceWrite("complete", completionErr == nil)
		if completionErr != nil {
			state.DegradedFlags.TraceUnavailable = true
			state.DegradedFlags.Reasons = appendUnique(state.DegradedFlags.Reasons, "business_trace_complete_failed")
			result.Trace.Degraded = state.DegradedFlags
		}
	}
	if result.HITL != nil {
		result.HITL.Trace = sanitizeTrace(result.Trace)
	}
	_ = compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, target *CampusGraphState) error {
		target.DegradedFlags = state.DegradedFlags
		target.FinalResult = result
		target.TraceMetadata = result.Trace
		return nil
	})
	metrics.ObserveCampusGlobalNode("finalize", string(result.Outcome), time.Since(started))
	span.SetAttributes(attribute.String("outcome", string(result.Outcome)),
		attribute.Int("citation_count", len(result.Citations)))
	span.End()
	return result, nil
}

func finalizeSnapshot(source *CampusGraphState) CampusGraphState {
	result := *source
	result.Slots = cloneStrings(source.Slots)
	result.CoverageRequirements = append([]evidence.CoverageRequirement(nil), source.CoverageRequirements...)
	result.DepartmentResults = append(result.DepartmentResults[:0:0], source.DepartmentResults...)
	result.DegradedFlags.Reasons = append([]string(nil), source.DegradedFlags.Reasons...)
	result.TraceMetadata.Metadata = sanitizedMetadata(source.TraceMetadata.Metadata)
	result.TraceMetadata.Events = append([]TraceEvent(nil), source.TraceMetadata.Events...)
	return result
}

func buildFinalResult(state CampusGraphState) CampusFinalResult {
	result := CampusFinalResult{TraceID: state.BusinessTraceID, ResponseID: state.ResponseID,
		SessionID: state.SessionID, Citations: []Citation{}, Confidence: state.AnswerDraft.Confidence,
		IntentType: state.Intent.Type, Verification: state.Verification,
		RetrievedCount: len(state.AggregatedEvidence.ValidEvidence), Trace: state.TraceMetadata}
	if state.Route != nil {
		route := *state.Route
		route.DepartmentIDs = append([]fact.DepartmentID(nil), state.Route.DepartmentIDs...)
		route.DepartmentNames = append([]string(nil), state.Route.DepartmentNames...)
		result.Route = &route
		result.DepartmentIDs = append([]fact.DepartmentID(nil), route.DepartmentIDs...)
	}
	switch {
	case state.Intent.Decision == DecisionClarify && state.Clarification != nil:
		result.Outcome = OutcomeClarification
		result.Answer = state.Clarification.Question
		result.Verification = VerificationResult{Outcome: VerificationLimited, Passed: false, Score: 1,
			Issues: []VerificationIssue{{Code: "CLARIFICATION_REQUIRED", Message: "required input is missing", Blocking: true}}}
	case state.Intent.Decision == DecisionFallback:
		result.Outcome = OutcomeFallback
		result.Answer = "Which campus service or department is your question about?"
		result.Verification = VerificationResult{Outcome: VerificationFail, Passed: false, Score: 0,
			Issues: []VerificationIssue{{Code: "NO_LEGAL_ROUTE", Message: "no authorized department route", Blocking: true}}}
	case state.Verification.Outcome == VerificationPass:
		result.Outcome = OutcomeAnswered
		result.Answer, result.Citations = renderVerifiedAnswer(state.AnswerDraft, state.AggregatedEvidence.CitationAllowlist, nil)
	case state.Verification.Outcome == VerificationLimited:
		result.Outcome = OutcomeLimited
		result.Answer, result.Citations = renderVerifiedAnswer(state.AnswerDraft, state.AggregatedEvidence.CitationAllowlist,
			stringSet(state.Verification.SupportedClaims))
		result.Answer = appendMissingDisclosure(result.Answer, state.Coverage.Missing)
	case state.Verification.Outcome == VerificationHITL:
		result.Outcome = OutcomeHITL
		result.Answer = "This question has been referred for human review."
		result.HITL = &HITLResult{Reason: state.Verification.RetryReason,
			RelevantEvidenceIDs: validUsedEvidence(state.AnswerDraft.UsedEvidenceIDs, state.AggregatedEvidence.CitationAllowlist),
			MissingRequirements: append([]string(nil), state.Coverage.Missing...),
			ConflictSummary:     conflictSummary(state.Verification.Issues),
			DepartmentResults:   append([]department.DepartmentResult(nil), state.DepartmentResults...), Trace: sanitizeTrace(state.TraceMetadata)}
	default:
		result.Outcome = OutcomeFailed
		result.Answer = "I could not verify an answer. Try again later or contact campus support."
	}
	if strings.TrimSpace(result.Answer) == "" {
		result.Answer = "I could not find enough verified information to answer."
	}
	renderRefundStatus(state, &result)
	result.Trace.Verification = result.Verification
	result.Trace.FinalOutcome = result.Outcome
	return result
}

func renderVerifiedAnswer(draft AnswerDraft, allowlist evidence.CitationAllowlist,
	selected map[string]struct{}) (string, []Citation) {
	used := make([]evidence.EvidenceID, 0)
	for _, claim := range draft.Claims {
		if selected != nil {
			if _, ok := selected[claim.ClaimID]; !ok {
				continue
			}
		}
		claimIDs := validUsedEvidence(claim.EvidenceIDs, allowlist)
		used = append(used, claimIDs...)
	}
	used = uniqueEvidenceIDs(used)
	if len(used) == 0 && selected == nil {
		used = validUsedEvidence(draft.UsedEvidenceIDs, allowlist)
	}
	display := sharedevidence.DisplayCitationMap(evidenceIDStrings(used))
	stableToDisplay := make(map[evidence.EvidenceID]string, len(display))
	for label, stable := range display {
		stableToDisplay[evidence.EvidenceID(stable)] = label
	}
	// Re-render claim markers after the final first-use map is known.
	parts := make([]string, 0, len(draft.Claims))
	for _, claim := range draft.Claims {
		if selected != nil {
			if _, ok := selected[claim.ClaimID]; !ok {
				continue
			}
		}
		text := strings.TrimSpace(claim.Text)
		if text == "" {
			continue
		}
		markers := ""
		for _, id := range uniqueEvidenceIDs(validUsedEvidence(claim.EvidenceIDs, allowlist)) {
			if label := stableToDisplay[id]; label != "" {
				markers += " [" + label + "]"
			}
		}
		parts = append(parts, text+markers)
	}
	if len(parts) == 0 && selected == nil {
		parts = append(parts, strings.TrimSpace(draft.AnswerText))
	}
	citations := make([]Citation, 0, len(used))
	for _, id := range used {
		item := allowlist[id]
		citations = append(citations, citationFromEvidence(stableToDisplay[id], item))
	}
	return strings.Join(parts, "\n"), citations
}

func citationFromEvidence(display string, item evidence.GovernedEvidence) Citation {
	source := citationSource(item)
	return Citation{DisplayID: display, EvidenceID: item.ID, DocumentID: item.DocumentID,
		DocumentTitle: item.Title, DepartmentID: item.DepartmentID, ChunkIndex: metadataInt(item.Metadata, "chunk_index"),
		SectionPath: append([]string(nil), item.SectionPath...), Snippet: truncateRunes(item.Content, 280),
		SourceURL: source.URL, ReviewedAt: source.ReviewedAt, CampusScope: source.CampusScope, Authority: source.Authority}
}

func metadataInt(metadata map[string]any, key string) int {
	switch value := metadata[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case string:
		parsed, _ := strconv.Atoi(value)
		return parsed
	default:
		return 0
	}
}

func truncateRunes(value string, maximum int) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= maximum {
		return value
	}
	runes := []rune(value)
	return string(runes[:maximum])
}

func validUsedEvidence(values []evidence.EvidenceID, allowlist evidence.CitationAllowlist) []evidence.EvidenceID {
	result := make([]evidence.EvidenceID, 0, len(values))
	for _, id := range values {
		if _, ok := allowlist[id]; ok {
			result = append(result, id)
		}
	}
	return uniqueEvidenceIDs(result)
}

func uniqueEvidenceIDs(values []evidence.EvidenceID) []evidence.EvidenceID {
	seen := map[evidence.EvidenceID]struct{}{}
	result := make([]evidence.EvidenceID, 0, len(values))
	for _, id := range values {
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func evidenceIDStrings(values []evidence.EvidenceID) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, string(value))
	}
	return result
}

func appendMissingDisclosure(answer string, missing []string) string {
	missing = uniqueStrings(missing)
	if len(missing) == 0 {
		return answer
	}
	if strings.TrimSpace(answer) != "" {
		answer += "\n"
	}
	return answer + "Still to confirm: " + strings.Join(missing, ", ") + "."
}

func stringSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func safeEntities(slots map[string]string) map[string]string {
	result := map[string]string{}
	for _, key := range []string{"campus", "program", "course", "semester", "document_type"} {
		if value := strings.TrimSpace(slots[key]); value != "" {
			result[key] = value
		}
	}
	return result
}

func conflictSummary(issues []VerificationIssue) string {
	for _, issue := range issues {
		if issue.Code == issueEvidenceConflict {
			return issue.Message
		}
	}
	return ""
}

func sanitizeTrace(trace GlobalTraceData) GlobalTraceData {
	trace.Metadata = sanitizedMetadata(trace.Metadata)
	return trace
}

func sanitizedMetadata(source map[string]string) map[string]string {
	result := map[string]string{}
	for _, key := range []string{"trace_id", "client", "locale", "request_source"} {
		if value := strings.TrimSpace(source[key]); value != "" {
			result[key] = value
		}
	}
	return result
}
