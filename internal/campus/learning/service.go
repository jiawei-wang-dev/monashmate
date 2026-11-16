package learning

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

const DefaultTraceRetention = 30 * 24 * time.Hour

const (
	MaxTraceQueryBytes      = 16 << 10
	MaxTraceEventPayload    = 256 << 10
	MaxTraceSnapshotBytes   = 2 << 20
	MaxFeedbackTextBytes    = 8 << 10
	MaxCompatibilityIDBytes = 128
)

type Service struct {
	store Store
	model AttributionModel
	now   func() time.Time
	newID func(string) (string, error)
}

func NewService(store Store, model AttributionModel) (*Service, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: store is required", ErrInvalidArgument)
	}
	return &Service{store: store, model: model, now: func() time.Time { return time.Now().UTC() }, newID: randomID}, nil
}

// Start implements graph.BusinessTraceRecorder. Query text is retained because
// replay requires it; security metadata is redacted before persistence.
func (s *Service) Start(ctx context.Context, value graph.BusinessTraceStart) (string, error) {
	if strings.TrimSpace(value.RequestID) == "" || strings.TrimSpace(value.ResponseID) == "" ||
		strings.TrimSpace(value.SessionID) == "" || strings.TrimSpace(value.UserID) == "" ||
		strings.TrimSpace(value.Query) == "" || value.AsOf.IsZero() {
		return "", fmt.Errorf("%w: trace identity, owner, query, and as-of are required", ErrInvalidArgument)
	}
	if len(value.Query) > MaxTraceQueryBytes {
		return "", fmt.Errorf("%w: trace query exceeds size limit", ErrInvalidArgument)
	}
	if value.TraceID == "" {
		id, err := s.newID("ctr_")
		if err != nil {
			return "", err
		}
		value.TraceID = id
	}
	value.StructuredInput.Metadata = redactMetadata(value.StructuredInput.Metadata)
	if value.StartedAt.IsZero() {
		value.StartedAt = s.now()
	}
	if value.RetentionUntil.IsZero() {
		value.RetentionUntil = value.StartedAt.Add(DefaultTraceRetention)
	}
	if value.Mode == "" {
		value.Mode = graph.ExecutionModeOnline
	}
	if err := s.store.CreateTrace(ctx, value); err != nil {
		return "", err
	}
	return value.TraceID, nil
}

func (s *Service) Append(ctx context.Context, traceID string, event graph.BusinessTraceEvent) error {
	if strings.TrimSpace(traceID) == "" || strings.TrimSpace(string(event.Type)) == "" {
		return fmt.Errorf("%w: trace ID and event type are required", ErrInvalidArgument)
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = s.now()
	}
	payload, err := json.Marshal(event.Payload)
	if err != nil || len(payload) > MaxTraceEventPayload {
		return fmt.Errorf("%w: trace event payload exceeds size limit", ErrInvalidArgument)
	}
	return s.store.AppendTraceEvent(ctx, traceID, event)
}

func (s *Service) Complete(ctx context.Context, traceID string, value graph.BusinessTraceCompletion) error {
	if strings.TrimSpace(traceID) == "" || strings.TrimSpace(value.Status) == "" {
		return fmt.Errorf("%w: trace ID and status are required", ErrInvalidArgument)
	}
	if value.CompletedAt.IsZero() {
		value.CompletedAt = s.now()
	}
	snapshot, err := json.Marshal(value.Snapshot)
	if err != nil || len(snapshot) > MaxTraceSnapshotBytes {
		return fmt.Errorf("%w: trace snapshot exceeds size limit", ErrInvalidArgument)
	}
	return s.store.CompleteTrace(ctx, traceID, value)
}

func (s *Service) GetTrace(ctx context.Context, principal auth.Principal, traceID string) (BusinessTrace, error) {
	trace, err := s.store.GetTrace(ctx, strings.TrimSpace(traceID))
	if err != nil {
		return BusinessTrace{}, err
	}
	if !principal.IsSystemAdmin && principal.Role != auth.RoleSystemAdmin && trace.Start.UserID != principal.UserID {
		return BusinessTrace{}, ErrForbidden
	}
	return trace, nil
}

func (s *Service) ListTraceEvents(ctx context.Context, principal auth.Principal, traceID string) ([]TraceEvent, error) {
	if _, err := s.GetTrace(ctx, principal, traceID); err != nil {
		return nil, err
	}
	return s.store.ListTraceEvents(ctx, traceID)
}

func (s *Service) CreateFeedback(ctx context.Context, principal auth.Principal, input FeedbackInput,
	signals AttributionSignals) (Feedback, []Attribution, error) {
	trace, err := s.store.GetTrace(ctx, strings.TrimSpace(input.TraceID))
	if err != nil {
		return Feedback{}, nil, err
	}
	if !principal.IsSystemAdmin && principal.Role != auth.RoleSystemAdmin && trace.Start.UserID != principal.UserID {
		return Feedback{}, nil, ErrForbidden
	}
	input.ResponseID = strings.TrimSpace(input.ResponseID)
	if input.ResponseID == "" || input.ResponseID != trace.Start.ResponseID {
		return Feedback{}, nil, fmt.Errorf("%w: response does not belong to trace", ErrForbidden)
	}
	input.Comment, input.Correction = strings.TrimSpace(input.Comment), strings.TrimSpace(input.Correction)
	if len(input.Comment) > MaxFeedbackTextBytes || len(input.Correction) > MaxFeedbackTextBytes {
		return Feedback{}, nil, fmt.Errorf("%w: feedback text exceeds size limit", ErrInvalidArgument)
	}
	if !validFeedbackType(input.Type) || !validFeedbackReason(input.Reason) {
		return Feedback{}, nil, fmt.Errorf("%w: feedback type or reason is invalid", ErrInvalidArgument)
	}
	if input.Type == FeedbackNotHelpful && input.Reason == ReasonNone {
		return Feedback{}, nil, fmt.Errorf("%w: negative feedback requires a bounded reason", ErrInvalidArgument)
	}
	if err := validateFeedbackReferences(trace, input); err != nil {
		return Feedback{}, nil, err
	}
	id, err := s.newID("cfb_")
	if err != nil {
		return Feedback{}, nil, err
	}
	value := Feedback{ID: id, FeedbackInput: input, SessionID: trace.Start.SessionID,
		UserID: trace.Start.UserID, CreatedAt: s.now()}
	attributions := []Attribution{}
	if input.Type == FeedbackNotHelpful {
		attributions = deterministicAttribution(trace, value, signals)
		if len(attributions) == 0 && s.model != nil {
			proposed, modelErr := s.model.Classify(ctx, trace, value, signals)
			if modelErr == nil {
				attributions = validateAttributions(proposed, "model")
			}
		}
	}
	if err := s.store.CreateFeedback(ctx, value, attributions); err != nil {
		return Feedback{}, nil, err
	}
	metrics.ObserveCampusFeedback(string(value.Type), string(value.Reason))
	for _, attribution := range attributions {
		metrics.ObserveCampusAttribution(string(attribution.Gap))
	}
	return value, attributions, nil
}

type CompatibilityFeedbackInput struct {
	SessionID string
	Query     string
	Signal    string
	Answer    string
}

type CompatibilityTraceStore interface {
	FindLatestTraceBySession(context.Context, string, string, string) (BusinessTrace, error)
}

func (s *Service) CreateCompatibilityFeedback(ctx context.Context, principal auth.Principal,
	input CompatibilityFeedbackInput) (string, error) {
	store, ok := s.store.(CompatibilityTraceStore)
	if !ok {
		return "", fmt.Errorf("%w: compatibility trace lookup unavailable", ErrUnavailable)
	}
	input.SessionID, input.Query, input.Answer = strings.TrimSpace(input.SessionID), strings.TrimSpace(input.Query), strings.TrimSpace(input.Answer)
	if input.SessionID == "" || input.Query == "" || len(input.SessionID) > MaxCompatibilityIDBytes ||
		len(input.Query) > MaxTraceQueryBytes || len(input.Answer) > MaxFeedbackTextBytes {
		return "", ErrInvalidArgument
	}
	signal := strings.ToLower(strings.TrimSpace(input.Signal))
	kind, reason, correction := FeedbackType(""), ReasonNone, ""
	switch signal {
	case "up":
		kind = FeedbackHelpful
	case "down":
		kind, reason = FeedbackNotHelpful, ReasonOther
	case "correction":
		kind, reason, correction = FeedbackNotHelpful, ReasonIncorrect, input.Answer
	default:
		return "", ErrInvalidArgument
	}
	trace, err := store.FindLatestTraceBySession(ctx, principal.UserID, input.SessionID, input.Query)
	if err != nil {
		return "", err
	}
	evidenceIDs := append([]evidence.EvidenceID(nil), trace.Snapshot.Finalize.EvidenceIDs...)
	claimIDs := make([]string, 0, len(trace.Snapshot.Synthesis.Claims))
	for _, claim := range trace.Snapshot.Synthesis.Claims {
		claimIDs = append(claimIDs, claim.ClaimID)
	}
	_, _, err = s.CreateFeedback(ctx, principal, FeedbackInput{TraceID: trace.Start.TraceID,
		ResponseID: trace.Start.ResponseID, Type: kind, Reason: reason, Correction: correction,
		EvidenceIDs: evidenceIDs, ClaimIDs: claimIDs}, AttributionSignals{})
	if err != nil {
		return "", err
	}
	return signal, nil
}

func (s *Service) CreateCompatibilitySignal(ctx context.Context, principal auth.Principal,
	input CompatibilityFeedbackInput) (string, error) {
	store, ok := s.store.(CompatibilityTraceStore)
	if !ok {
		return "", fmt.Errorf("%w: compatibility trace lookup unavailable", ErrUnavailable)
	}
	input.SessionID, input.Query = strings.TrimSpace(input.SessionID), strings.TrimSpace(input.Query)
	if input.SessionID == "" || input.Query == "" || len(input.SessionID) > MaxCompatibilityIDBytes || len(input.Query) > MaxTraceQueryBytes {
		return "", ErrInvalidArgument
	}
	signal := strings.ToLower(strings.TrimSpace(input.Signal))
	eventTypes := map[string]graph.BusinessEventType{
		"copy": graph.EventFeedbackCopy, "follow_up": graph.EventFeedbackFollowUp, "abandon": graph.EventFeedbackAbandon,
	}
	eventType, exists := eventTypes[signal]
	if !exists {
		return "", ErrInvalidArgument
	}
	trace, err := store.FindLatestTraceBySession(ctx, principal.UserID, input.SessionID, input.Query)
	if err != nil {
		return "", err
	}
	if err := s.Append(ctx, trace.Start.TraceID, graph.BusinessTraceEvent{Type: eventType, Outcome: "observed", Payload: map[string]string{"signal": signal}}); err != nil {
		return "", err
	}
	return signal, nil
}

func (s *Service) CreateCandidateFromFeedback(ctx context.Context, principal auth.Principal, feedbackID,
	version, configurationRef, description string) (StrategyCandidate, error) {
	feedback, attributions, err := s.store.GetFeedback(ctx, strings.TrimSpace(feedbackID))
	if err != nil {
		return StrategyCandidate{}, err
	}
	trace, err := s.store.GetTrace(ctx, feedback.TraceID)
	if err != nil {
		return StrategyCandidate{}, err
	}
	if !principal.IsSystemAdmin && principal.Role != auth.RoleSystemAdmin && trace.Start.UserID != principal.UserID {
		return StrategyCandidate{}, ErrForbidden
	}
	primary := GapType("")
	for _, item := range attributions {
		if item.Primary {
			primary = item.Gap
			break
		}
	}
	if primary == "" {
		return StrategyCandidate{}, fmt.Errorf("%w: feedback has no primary attribution", ErrInvalidArgument)
	}
	candidateType := map[GapType]CandidateType{GapIntent: CandidateIntentRoute, GapRetrieval: CandidateRetrieval,
		GapKnowledge: CandidateKnowledge, GapGeneration: CandidateSynthesisVerify}[primary]
	id, err := s.newID("cand_")
	if err != nil {
		return StrategyCandidate{}, err
	}
	now := s.now()
	value := StrategyCandidate{ID: id, SourceFeedbackID: feedback.ID, Type: candidateType,
		Version: strings.TrimSpace(version), ConfigurationRef: strings.TrimSpace(configurationRef),
		Description: strings.TrimSpace(description), Status: CandidatePending, CreatedAt: now, UpdatedAt: now}
	if value.Version == "" || value.Description == "" {
		return StrategyCandidate{}, fmt.Errorf("%w: candidate version and description are required", ErrInvalidArgument)
	}
	if err := s.store.CreateCandidate(ctx, value); err != nil {
		return StrategyCandidate{}, err
	}
	return value, nil
}

func (s *Service) UpdateCandidateStatus(ctx context.Context, principal auth.Principal, id string,
	status CandidateStatus) error {
	if principal.Role != auth.RoleSystemAdmin && !principal.IsSystemAdmin {
		return ErrForbidden
	}
	// Promotion requires regression completion or the transactional review service.
	if status != CandidateRejected {
		return ErrInvalidArgument
	}
	return s.store.UpdateCandidateStatus(ctx, strings.TrimSpace(id), status, s.now())
}

func deterministicAttribution(trace BusinessTrace, feedback Feedback, signals AttributionSignals) []Attribution {
	items := []Attribution{}
	intentMismatch := signals.ExpectedIntent != "" && signals.ExpectedIntent != trace.Snapshot.Intent.Type
	routeMismatch := len(signals.ExpectedDepartments) > 0 && !sameDepartments(signals.ExpectedDepartments, routeDepartments(trace.Snapshot.Route))
	if feedback.Reason == ReasonWrongDepartment || intentMismatch || routeMismatch {
		items = append(items, Attribution{Gap: GapIntent, Confidence: .98, Source: "deterministic", ReasonCode: "intent_or_route_mismatch"})
	}
	missingExpected := len(signals.ExpectedEvidenceIDs) > 0 && !containsAllEvidence(trace.Snapshot.Evidence, signals.ExpectedEvidenceIDs)
	if missingExpected && signals.GoldEvidenceExists {
		items = append(items, Attribution{Gap: GapRetrieval, Confidence: .95, Source: "deterministic", ReasonCode: "gold_evidence_not_retrieved"})
	}
	knowledgeMissing := false
	for _, key := range trace.Snapshot.Coverage.Missing {
		if exists, known := signals.KnowledgeExists[key]; known && !exists {
			knowledgeMissing = true
		}
	}
	if knowledgeMissing || (feedback.Reason == ReasonIncomplete && len(trace.Snapshot.Coverage.Missing) > 0 && !signals.GoldEvidenceExists) {
		items = append(items, Attribution{Gap: GapKnowledge, Confidence: .92, Source: "deterministic", ReasonCode: "authoritative_knowledge_missing"})
	}
	if signals.GeneratedClaimWrong || feedback.Reason == ReasonCitationProblem ||
		(feedback.Reason == ReasonIncorrect && trace.Snapshot.Coverage.Complete) {
		items = append(items, Attribution{Gap: GapGeneration, Confidence: .95, Source: "deterministic", ReasonCode: "evidence_available_answer_wrong"})
	}
	items = dedupeAttributions(items)
	if len(items) > 0 {
		items[0].Primary = true
	}
	return items
}

func validateAttributions(values []Attribution, source string) []Attribution {
	result := []Attribution{}
	for _, item := range values {
		if item.Gap != GapIntent && item.Gap != GapRetrieval && item.Gap != GapKnowledge && item.Gap != GapGeneration {
			continue
		}
		if item.Confidence < 0 || item.Confidence > 1 {
			continue
		}
		item.Source = source
		item.ReasonCode = strings.TrimSpace(item.ReasonCode)
		result = append(result, item)
	}
	result = dedupeAttributions(result)
	for index := range result {
		result[index].Primary = index == 0
	}
	return result
}

func dedupeAttributions(values []Attribution) []Attribution {
	seen := map[GapType]struct{}{}
	result := []Attribution{}
	for _, item := range values {
		if _, ok := seen[item.Gap]; ok {
			continue
		}
		seen[item.Gap] = struct{}{}
		result = append(result, item)
	}
	return result
}

func validateFeedbackReferences(trace BusinessTrace, input FeedbackInput) error {
	evidenceSet := map[evidence.EvidenceID]struct{}{}
	for _, item := range trace.Snapshot.Evidence {
		evidenceSet[item.EvidenceID] = struct{}{}
	}
	for _, id := range input.EvidenceIDs {
		if _, ok := evidenceSet[id]; !ok {
			return ErrEvidenceNotInTrace
		}
	}
	claimSet := map[string]struct{}{}
	for _, claim := range trace.Snapshot.Synthesis.Claims {
		claimSet[claim.ClaimID] = struct{}{}
	}
	for _, id := range input.ClaimIDs {
		if _, ok := claimSet[id]; !ok {
			return ErrClaimNotInTrace
		}
	}
	return nil
}

func validFeedbackType(value FeedbackType) bool {
	return value == FeedbackHelpful || value == FeedbackNotHelpful
}
func validFeedbackReason(value FeedbackReason) bool {
	switch value {
	case ReasonNone, ReasonIncorrect, ReasonIncomplete, ReasonOutdated, ReasonWrongDepartment,
		ReasonCitationProblem, ReasonUnclear, ReasonOther:
		return true
	}
	return false
}

func routeDepartments(route *graph.RouteResult) []fact.DepartmentID {
	if route == nil {
		return nil
	}
	return route.DepartmentIDs
}

func sameDepartments(left, right []fact.DepartmentID) bool {
	left, right = append([]fact.DepartmentID(nil), left...), append([]fact.DepartmentID(nil), right...)
	sort.Slice(left, func(i, j int) bool { return left[i] < left[j] })
	sort.Slice(right, func(i, j int) bool { return right[i] < right[j] })
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func containsAllEvidence(values []graph.EvidenceTraceItem, expected []evidence.EvidenceID) bool {
	seen := map[evidence.EvidenceID]struct{}{}
	for _, item := range values {
		if item.Accepted {
			seen[item.EvidenceID] = struct{}{}
		}
	}
	for _, id := range expected {
		if _, ok := seen[id]; !ok {
			return false
		}
	}
	return true
}

func redactMetadata(values map[string]string) map[string]string {
	result := map[string]string{}
	for key, value := range values {
		lower := strings.ToLower(key)
		if strings.Contains(lower, "authorization") || strings.Contains(lower, "token") ||
			strings.Contains(lower, "password") || strings.Contains(lower, "secret") {
			continue
		}
		result[key] = value
	}
	return result
}

func randomID(prefix string) (string, error) {
	var value [12]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(value[:]), nil
}
