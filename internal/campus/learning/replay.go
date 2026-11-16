package learning

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

type GraphExecutor interface {
	Run(context.Context, graph.Request) (graph.CampusFinalResult, error)
}

// HistoricalGraphExecutor is deliberately separate from the online graph. It
// must use a replay-only fact reader and must never relax online active-only validation.
type HistoricalGraphExecutor interface {
	RunHistorical(context.Context, graph.Request) (graph.CampusFinalResult, error)
}

func (s *Service) CreateReplayFromTrace(ctx context.Context, principal auth.Principal, traceID, suite string,
	policy ReplayPolicy) (ReplayCase, error) {
	trace, err := s.GetTrace(ctx, principal, traceID)
	if err != nil {
		return ReplayCase{}, err
	}
	if policy != ReplayHistorical && policy != ReplayCurrentPolicy {
		return ReplayCase{}, ErrInvalidArgument
	}
	id, err := s.newID("replay_")
	if err != nil {
		return ReplayCase{}, err
	}
	now := s.now()
	caseValue := ReplayCase{ID: id, SuiteName: strings.TrimSpace(suite), SourceTraceID: trace.Start.TraceID,
		Status: ReplayCandidate, Policy: policy, Query: trace.Start.Query,
		StructuredInput: trace.Start.StructuredInput, Principal: replayPrincipal(trace), AsOf: trace.Start.AsOf,
		Expectations: expectationsFromTrace(trace), CreatedAt: now, UpdatedAt: now}
	caseValue.StructuredInput.Metadata = redactMetadata(caseValue.StructuredInput.Metadata)
	if caseValue.SuiteName == "" {
		return ReplayCase{}, fmt.Errorf("%w: replay suite is required", ErrInvalidArgument)
	}
	if err := s.store.CreateReplayCase(ctx, caseValue); err != nil {
		return ReplayCase{}, err
	}
	return caseValue, nil
}

func (s *Service) CreateReplayCase(ctx context.Context, principal auth.Principal, value ReplayCase) (ReplayCase, error) {
	if principal.Role != auth.RoleSystemAdmin && !principal.IsSystemAdmin {
		return ReplayCase{}, ErrForbidden
	}
	if strings.TrimSpace(value.ID) == "" {
		id, err := s.newID("replay_")
		if err != nil {
			return ReplayCase{}, err
		}
		value.ID = id
	}
	value.SuiteName, value.Query = strings.TrimSpace(value.SuiteName), strings.TrimSpace(value.Query)
	if value.SuiteName == "" || value.Query == "" || value.AsOf.IsZero() || strings.TrimSpace(value.Principal.UserID) == "" {
		return ReplayCase{}, fmt.Errorf("%w: replay suite, query, principal, and as-of are required", ErrInvalidArgument)
	}
	if value.Status == "" {
		value.Status = ReplayCandidate
	}
	if value.Policy == "" {
		value.Policy = ReplayCurrentPolicy
	}
	value = sanitizeReplayCase(value)
	value.StructuredInput.Metadata = redactMetadata(value.StructuredInput.Metadata)
	now := s.now()
	value.CreatedAt, value.UpdatedAt = now, now
	if err := s.store.CreateReplayCase(ctx, value); err != nil {
		return ReplayCase{}, err
	}
	return value, nil
}

func sanitizeReplayCase(value ReplayCase) ReplayCase {
	digest := sha256.Sum256([]byte(value.Principal.UserID))
	value.Principal.UserID = fmt.Sprintf("replay-%x", digest[:8])
	value.Principal.Username, value.Principal.DisplayName = "", ""
	if value.SessionFocus != nil {
		focus := *value.SessionFocus
		focus.UserID, focus.SessionID = value.Principal.UserID, "replay:"+value.ID
		focus.Metadata = redactMetadata(focus.Metadata)
		value.SessionFocus = &focus
	}
	for index := range value.MemorySnapshot {
		value.MemorySnapshot[index].Owner = value.Principal.UserID
		value.MemorySnapshot[index].Provenance.ActorID = ""
		value.MemorySnapshot[index].Metadata = redactMetadata(value.MemorySnapshot[index].Metadata)
	}
	return value
}

func (s *Service) UpdateReplayStatus(ctx context.Context, principal auth.Principal, id string, status ReplayStatus) error {
	if principal.Role != auth.RoleSystemAdmin && !principal.IsSystemAdmin {
		return ErrForbidden
	}
	if status != ReplayApproved && status != ReplayRejected {
		return ErrInvalidArgument
	}
	return s.store.UpdateReplayStatus(ctx, strings.TrimSpace(id), status, s.now())
}

func (s *Service) RunReplay(ctx context.Context, executor GraphExecutor, value ReplayCase) (ReplayResult, error) {
	if executor == nil {
		return ReplayResult{}, fmt.Errorf("%w: replay executor is required", ErrInvalidArgument)
	}
	request := ReplayRequest(value)
	started := time.Now()
	var output graph.CampusFinalResult
	var err error
	if value.Policy == ReplayHistorical {
		historical, ok := executor.(HistoricalGraphExecutor)
		if !ok {
			return ReplayResult{}, ErrHistoricalReplayUnavailable
		}
		output, err = historical.RunHistorical(ctx, request)
	} else {
		output, err = executor.Run(ctx, request)
	}
	if err != nil {
		metrics.ObserveCampusReplay("error")
		return ReplayResult{}, err
	}
	result := evaluateReplay(value, output, time.Since(started))
	metrics.ObserveCampusReplay(map[bool]string{true: "pass", false: "fail"}[result.Passed])
	return result, nil
}

func expectationsFromTrace(trace BusinessTrace) ReplayExpectations {
	requirements := make([]string, 0, len(trace.Snapshot.Coverage.Requirements))
	for _, item := range trace.Snapshot.Coverage.Requirements {
		requirements = append(requirements, item.Key)
	}
	evidenceIDs := append([]evidence.EvidenceID(nil), trace.Snapshot.Finalize.EvidenceIDs...)
	if len(evidenceIDs) == 0 {
		for _, item := range trace.Snapshot.Evidence {
			if item.Accepted {
				evidenceIDs = append(evidenceIDs, item.EvidenceID)
			}
		}
	}
	wanted := map[evidence.EvidenceID]struct{}{}
	for _, id := range evidenceIDs {
		wanted[id] = struct{}{}
	}
	documentIDs := []string{}
	for _, item := range trace.Snapshot.Evidence {
		if _, ok := wanted[item.EvidenceID]; ok {
			documentIDs = append(documentIDs, item.DocumentID)
		}
	}
	claims := make([]string, 0, len(trace.Snapshot.Synthesis.Claims))
	for _, item := range trace.Snapshot.Synthesis.Claims {
		claims = append(claims, item.ClaimID)
	}
	complete := trace.Snapshot.Coverage.Complete
	return ReplayExpectations{Intent: trace.Snapshot.Intent.Type, Departments: routeDepartments(trace.Snapshot.Route),
		Requirements: uniqueStrings(requirements), EvidenceIDs: uniqueEvidence(evidenceIDs), DocumentIDs: uniqueStrings(documentIDs),
		Outcome: trace.Outcome, ClaimIDs: uniqueStrings(claims), Verification: trace.Snapshot.Verification.Outcome,
		CoverageComplete: &complete}
}

func replayPrincipal(trace BusinessTrace) auth.Principal {
	digest := sha256.Sum256([]byte(trace.Start.UserID))
	role := auth.Role(trace.Start.Principal.Role)
	if !role.Valid() {
		role = auth.RoleStudent
	}
	return auth.Principal{UserID: fmt.Sprintf("replay-%x", digest[:8]), Role: role,
		DepartmentScope: auth.NewDepartmentScope(trace.Start.Principal.GlobalScope, trace.Start.Principal.DepartmentScope),
		IsSystemAdmin:   role == auth.RoleSystemAdmin}
}

func evaluateReplay(value ReplayCase, output graph.CampusFinalResult, duration time.Duration) ReplayResult {
	result := ReplayResult{CaseID: value.ID, Answer: output.Answer, Passed: true, FailureReasons: []string{}, Intent: output.IntentType,
		Departments: append([]fact.DepartmentID(nil), output.DepartmentIDs...), Outcome: output.Outcome,
		Verification: output.Verification.Outcome, CoverageComplete: output.Trace.Coverage.Complete,
		CitationValid: true, ToolCalls: output.Trace.ToolCalls, LatencyMS: duration.Milliseconds()}
	result.SynthesisRetries = output.Trace.Retry.SynthesisRetries
	for _, requirement := range output.Trace.Requirements {
		result.Requirements = append(result.Requirements, requirement.Key)
	}
	seenCitations := map[evidence.EvidenceID]struct{}{}
	for _, citation := range output.Citations {
		if citation.EvidenceID == "" {
			result.CitationValid = false
		}
		if _, exists := seenCitations[citation.EvidenceID]; exists {
			result.CitationValid = false
		}
		seenCitations[citation.EvidenceID] = struct{}{}
		result.EvidenceIDs = append(result.EvidenceIDs, citation.EvidenceID)
		result.DocumentIDs = append(result.DocumentIDs, citation.DocumentID)
		result.DocumentTitles = append(result.DocumentTitles, citation.DocumentTitle)
		if !value.Principal.DepartmentScope.Contains(citation.DepartmentID) {
			result.ScopeViolations++
		}
	}
	expected := value.Expectations
	check := func(ok bool, reason string) {
		if !ok {
			result.Passed = false
			result.FailureReasons = append(result.FailureReasons, reason)
		}
	}
	for _, fact := range expected.RequiredFacts {
		check(containsAnswerPhrase(result.Answer, fact), "required_fact_missing")
	}
	for _, claim := range expected.ForbiddenClaims {
		check(!containsAnswerPhrase(result.Answer, claim), "forbidden_claim_present")
	}
	if expected.Intent != "" {
		check(result.Intent == expected.Intent, "intent_mismatch")
	}
	if len(expected.Departments) > 0 {
		check(sameDepartments(result.Departments, expected.Departments), "route_mismatch")
	}
	if len(expected.Requirements) > 0 {
		check(containsAll(result.Requirements, expected.Requirements), "requirements_missing")
	}
	if len(expected.EvidenceIDs) > 0 {
		check(containsAllEvidenceIDs(result.EvidenceIDs, expected.EvidenceIDs), "expected_evidence_missing")
	}
	if len(expected.DocumentIDs) > 0 {
		check(containsAll(result.DocumentIDs, expected.DocumentIDs), "expected_document_missing")
	}
	if len(expected.DocumentTitles) > 0 {
		check(containsAll(result.DocumentTitles, expected.DocumentTitles), "expected_document_title_missing")
	}
	if expected.Outcome != "" {
		check(result.Outcome == expected.Outcome, "outcome_mismatch")
	}
	if expected.Verification != "" {
		check(result.Verification == expected.Verification, "verification_mismatch")
	}
	if expected.CoverageComplete != nil {
		check(result.CoverageComplete == *expected.CoverageComplete, "coverage_mismatch")
	}
	if expected.PermissionDenied {
		denied := false
		if output.Route != nil && len(value.StructuredInput.RequestedDepartments) == 1 {
			for _, rejection := range output.Route.Rejected {
				if rejection.DepartmentID == value.StructuredInput.RequestedDepartments[0] &&
					(rejection.Reason == "knowledge_permission_denied" || rejection.Reason == "principal_scope_denied") {
					denied = true
				}
			}
		}
		check(denied && len(output.Citations) == 0 && len(output.DepartmentIDs) == 0, "permission_denial_not_enforced")
	}
	check(result.CitationValid, "citation_invalid")
	check(result.ScopeViolations == 0, "scope_violation")
	return result
}

type qaFixture struct {
	ID            string            `json:"id"`
	DepartmentID  fact.DepartmentID `json:"dept_id"`
	Query         string            `json:"query"`
	RelevantFiles []string          `json:"relevant_files"`
}

func LoadQAFixture(reader io.Reader, suite string, principal auth.Principal, asOf time.Time) ([]ReplayCase, error) {
	var source []qaFixture
	if err := json.NewDecoder(reader).Decode(&source); err != nil {
		return nil, fmt.Errorf("decode QA fixture: %w", err)
	}
	result := make([]ReplayCase, 0, len(source))
	coverageComplete := true
	for _, item := range source {
		result = append(result, ReplayCase{ID: "qa-" + item.ID, SuiteName: suite, Status: ReplayApproved,
			Policy: ReplayCurrentPolicy, Query: item.Query, Principal: principal, AsOf: asOf,
			StructuredInput: graph.StructuredInput{RequestedDepartments: []fact.DepartmentID{item.DepartmentID}},
			Expectations: ReplayExpectations{Intent: graph.IntentKnowledgeQuery,
				Departments: []fact.DepartmentID{item.DepartmentID}, DocumentTitles: append([]string(nil), item.RelevantFiles...),
				Outcome: graph.OutcomeAnswered, Verification: graph.VerificationPass, CoverageComplete: &coverageComplete}})
	}
	return result, nil
}

// Phase9StructuredCases adds graph-behavior fixtures to the same suite as the
// real-document QA adapter. Scenario metadata selects deterministic test
// adapters; it is data, never an authorization override.
func Phase9StructuredCases(suite string, principal auth.Principal, asOf time.Time) []ReplayCase {
	complete, incomplete := true, false
	values := []struct {
		id       string
		scenario string
		outcome  graph.FinalOutcome
		verify   graph.VerificationOutcome
		coverage *bool
	}{
		{"multi-department", "multi_department", graph.OutcomeAnswered, graph.VerificationPass, &complete},
		{"clarification", "clarification", graph.OutcomeClarification, graph.VerificationLimited, nil},
		{"limited-response", "coverage_incomplete", graph.OutcomeLimited, graph.VerificationLimited, &incomplete},
		{"partial-department", "partial_department_failure", graph.OutcomeLimited, graph.VerificationLimited, &incomplete},
		{"citation-invalid", "citation_hallucination", graph.OutcomeHITL, graph.VerificationHITL, nil},
		{"wrong-scope", "wrong_scope", graph.OutcomeFallback, graph.VerificationFail, nil},
		{"stale-version", "stale_version", graph.OutcomeLimited, graph.VerificationLimited, &incomplete},
		{"retry-path", "retry_path", graph.OutcomeAnswered, graph.VerificationPass, &complete},
		{"hitl", "hitl", graph.OutcomeHITL, graph.VerificationHITL, nil},
	}
	result := make([]ReplayCase, 0, len(values))
	for _, value := range values {
		result = append(result, ReplayCase{ID: "graph-" + value.id, SuiteName: suite, Status: ReplayApproved,
			Policy: ReplayCurrentPolicy, Query: "structured regression scenario: " + value.id,
			Principal: principal, AsOf: asOf, StructuredInput: graph.StructuredInput{Metadata: map[string]string{"regression_scenario": value.scenario}},
			Expectations: ReplayExpectations{Outcome: value.outcome, Verification: value.verify, CoverageComplete: value.coverage}})
	}
	return result
}

func containsAll(values, expected []string) bool {
	seen := map[string]struct{}{}
	for _, value := range values {
		seen[value] = struct{}{}
	}
	for _, value := range expected {
		if _, ok := seen[value]; !ok {
			return false
		}
	}
	return true
}
func containsAllEvidenceIDs(values, expected []evidence.EvidenceID) bool {
	seen := map[evidence.EvidenceID]struct{}{}
	for _, value := range values {
		seen[value] = struct{}{}
	}
	for _, value := range expected {
		if _, ok := seen[value]; !ok {
			return false
		}
	}
	return true
}
func uniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
func uniqueEvidence(values []evidence.EvidenceID) []evidence.EvidenceID {
	seen := map[evidence.EvidenceID]struct{}{}
	result := []evidence.EvidenceID{}
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func containsAnswerPhrase(answer, phrase string) bool {
	normalize := func(value string) string { return strings.ToLower(strings.Join(strings.Fields(value), " ")) }
	text, target := []rune(normalize(answer)), []rune(normalize(phrase))
	if len(target) == 0 {
		return false
	}
	word := func(r rune) bool { return unicode.IsNumber(r) || (unicode.IsLetter(r) && !unicode.Is(unicode.Han, r)) }
	for i := 0; i+len(target) <= len(text); i++ {
		if string(text[i:i+len(target)]) != string(target) {
			continue
		}
		if i > 0 && word(target[0]) && word(text[i-1]) {
			continue
		}
		end := i + len(target)
		if end < len(text) && word(target[len(target)-1]) && word(text[end]) {
			continue
		}
		return true
	}
	return false
}

// ReplayRequest is shared by the workbench and controlled evaluation runner.
func ReplayRequest(value ReplayCase) graph.Request {
	return graph.Request{RequestID: "replay:" + value.ID, SessionID: "replay:" + value.ID,
		Principal: value.Principal, RawQuery: value.Query, StructuredInput: value.StructuredInput,
		AsOf: value.AsOf, ExecutionMode: graph.ExecutionModeReplay,
		Replay: &graph.ReplaySnapshot{SessionFocus: value.SessionFocus,
			MemoryCandidates: append([]memory.Candidate(nil), value.MemorySnapshot...)}}
}

// EvaluateReplay applies the same expectations used by governed regressions.
func EvaluateReplay(value ReplayCase, output graph.CampusFinalResult, duration time.Duration) ReplayResult {
	return evaluateReplay(value, output, duration)
}
