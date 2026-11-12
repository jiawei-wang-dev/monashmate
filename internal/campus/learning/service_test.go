package learning

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

func TestBusinessTraceRedactionAndOwnership(t *testing.T) {
	service, store := newTestService(t)
	traceID := createTestTrace(t, service, store)
	trace := store.traces[traceID]
	if trace.Start.StructuredInput.Metadata["authorization"] != "" || trace.Start.StructuredInput.Metadata["safe"] != "kept" {
		t.Fatalf("redacted metadata = %#v", trace.Start.StructuredInput.Metadata)
	}
	owner := testPrincipal("user-1")
	if _, err := service.GetTrace(context.Background(), owner, traceID); err != nil {
		t.Fatalf("owner GetTrace() = %v", err)
	}
	if _, err := service.GetTrace(context.Background(), testPrincipal("other"), traceID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("other user error = %v", err)
	}
}

func TestBusinessTraceAndFeedbackSizeBoundaries(t *testing.T) {
	service, store := newTestService(t)
	now := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	_, err := service.Start(context.Background(), graph.BusinessTraceStart{RequestID: "r", ResponseID: "response-size",
		SessionID: "s", UserID: "u", Query: strings.Repeat("q", MaxTraceQueryBytes+1), AsOf: now})
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("oversized query error=%v", err)
	}
	traceID := createTestTrace(t, service, store)
	err = service.Append(context.Background(), traceID, graph.BusinessTraceEvent{Type: graph.EventIntentCompleted,
		Payload: map[string]string{"value": strings.Repeat("x", MaxTraceEventPayload)}})
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("oversized event error=%v", err)
	}
	input := FeedbackInput{TraceID: traceID, ResponseID: "response-1", Type: FeedbackHelpful,
		Comment: strings.Repeat("x", MaxFeedbackTextBytes+1)}
	if _, _, err := service.CreateFeedback(context.Background(), testPrincipal("user-1"), input, AttributionSignals{}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("oversized feedback error=%v", err)
	}
}

func TestFeedbackOwnershipEvidenceClaimsAndAttribution(t *testing.T) {
	service, store := newTestService(t)
	traceID := createTestTrace(t, service, store)
	owner := testPrincipal("user-1")
	base := FeedbackInput{TraceID: traceID, ResponseID: "response-1", Type: FeedbackNotHelpful,
		Reason: ReasonIncorrect, EvidenceIDs: []evidence.EvidenceID{"EV-good"}, ClaimIDs: []string{"claim-1"}}
	if _, _, err := service.CreateFeedback(context.Background(), testPrincipal("other"), base, AttributionSignals{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("foreign feedback error = %v", err)
	}
	invalid := base
	invalid.EvidenceIDs = []evidence.EvidenceID{"EV-forged"}
	if _, _, err := service.CreateFeedback(context.Background(), owner, invalid, AttributionSignals{}); !errors.Is(err, ErrEvidenceNotInTrace) {
		t.Fatalf("forged evidence error = %v", err)
	}
	invalid = base
	invalid.ClaimIDs = []string{"claim-forged"}
	if _, _, err := service.CreateFeedback(context.Background(), owner, invalid, AttributionSignals{}); !errors.Is(err, ErrClaimNotInTrace) {
		t.Fatalf("forged claim error = %v", err)
	}
	feedback, attributions, err := service.CreateFeedback(context.Background(), owner, base,
		AttributionSignals{GeneratedClaimWrong: true})
	if err != nil || len(attributions) != 1 || attributions[0].Gap != GapGeneration || !attributions[0].Primary {
		t.Fatalf("feedback/attribution/error = %#v / %#v / %v", feedback, attributions, err)
	}
	if _, ok := store.feedback[feedback.ID]; !ok {
		t.Fatal("feedback not persisted")
	}
}

func TestDeterministicFailureAttribution(t *testing.T) {
	trace := sampleTrace()
	tests := []struct {
		name    string
		reason  FeedbackReason
		signals AttributionSignals
		want    []GapType
	}{
		{name: "intent", reason: ReasonWrongDepartment, want: []GapType{GapIntent}},
		{name: "retrieval", reason: ReasonIncomplete, signals: AttributionSignals{ExpectedEvidenceIDs: []evidence.EvidenceID{"EV-gold"}, GoldEvidenceExists: true}, want: []GapType{GapRetrieval}},
		{name: "knowledge", reason: ReasonIncomplete, signals: AttributionSignals{KnowledgeExists: map[string]bool{"missing-policy": false}}, want: []GapType{GapKnowledge}},
		{name: "generation", reason: ReasonIncorrect, signals: AttributionSignals{GeneratedClaimWrong: true}, want: []GapType{GapGeneration}},
		{name: "mixed", reason: ReasonIncorrect, signals: AttributionSignals{ExpectedEvidenceIDs: []evidence.EvidenceID{"EV-gold"}, GoldEvidenceExists: true, GeneratedClaimWrong: true}, want: []GapType{GapRetrieval, GapGeneration}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "knowledge" {
				trace.Snapshot.Coverage.Missing = []string{"missing-policy"}
				trace.Snapshot.Coverage.Complete = false
			} else {
				trace = sampleTrace()
			}
			values := deterministicAttribution(trace, Feedback{FeedbackInput: FeedbackInput{Reason: test.reason}}, test.signals)
			if len(values) != len(test.want) {
				t.Fatalf("attributions = %#v", values)
			}
			for index, want := range test.want {
				if values[index].Gap != want {
					t.Fatalf("attributions = %#v", values)
				}
			}
			if len(values) > 0 && !values[0].Primary {
				t.Fatal("primary attribution missing")
			}
		})
	}
}

func TestKnowledgeGapCreatesMaintenanceCandidateOnlyOnExplicitRequest(t *testing.T) {
	service, store := newTestService(t)
	traceID := createTestTrace(t, service, store)
	trace := store.traces[traceID]
	trace.Snapshot.Coverage.Complete = false
	trace.Snapshot.Coverage.Missing = []string{"missing-policy"}
	store.traces[traceID] = trace
	feedback, _, err := service.CreateFeedback(context.Background(), testPrincipal("user-1"), FeedbackInput{
		TraceID: traceID, ResponseID: "response-1", Type: FeedbackNotHelpful, Reason: ReasonIncomplete},
		AttributionSignals{KnowledgeExists: map[string]bool{"missing-policy": false}})
	if err != nil {
		t.Fatal(err)
	}
	if len(store.candidates) != 0 {
		t.Fatal("feedback automatically created a candidate")
	}
	candidate, err := service.CreateCandidateFromFeedback(context.Background(), testPrincipal("user-1"), feedback.ID,
		"knowledge-v2", "knowledge-ticket:42", "authoritative policy is missing")
	if err != nil || candidate.Type != CandidateKnowledge || candidate.Status != CandidatePending {
		t.Fatalf("candidate/error = %#v / %v", candidate, err)
	}
	if candidate.Status == CandidateApproved {
		t.Fatal("candidate was automatically deployed")
	}
}

func TestCompatibilityFeedbackResolvesOwnedTraceServerSide(t *testing.T) {
	store := newMemoryStore()
	trace := sampleTrace()
	trace.Start.TraceID, trace.Start.UserID, trace.Start.SessionID, trace.Start.Query = "trace-owned", "owner", "session", "question"
	trace.Start.ResponseID = "response-owned"
	trace.Status = "completed"
	store.traces[trace.Start.TraceID] = trace
	service, err := NewService(store, nil)
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{UserID: "owner", Role: auth.RoleStudent, DepartmentScope: auth.NewDepartmentScope(true, nil)}
	received, err := service.CreateCompatibilityFeedback(context.Background(), principal, CompatibilityFeedbackInput{
		SessionID: "session", Query: "question", Signal: "down"})
	if err != nil || received != "down" || len(store.feedback) != 1 {
		t.Fatalf("received=%q feedback=%d err=%v", received, len(store.feedback), err)
	}
	other := principal
	other.UserID = "other"
	if _, err := service.CreateCompatibilityFeedback(context.Background(), other, CompatibilityFeedbackInput{SessionID: "session", Query: "question", Signal: "up"}); err != ErrNotFound {
		t.Fatalf("cross-owner feedback error=%v", err)
	}
}

func TestCompatibilitySignalAppendsOwnedTraceEvent(t *testing.T) {
	store := newMemoryStore()
	trace := sampleTrace()
	trace.Start.TraceID, trace.Start.UserID, trace.Start.SessionID, trace.Start.Query = "trace-owned", "owner", "session", "question"
	store.traces[trace.Start.TraceID] = trace
	service, err := NewService(store, nil)
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{UserID: "owner", Role: auth.RoleStudent, DepartmentScope: auth.NewDepartmentScope(true, nil)}
	for _, signal := range []string{"copy", "follow_up", "abandon"} {
		received, signalErr := service.CreateCompatibilitySignal(context.Background(), principal, CompatibilityFeedbackInput{
			SessionID: "session", Query: "question", Signal: signal})
		if signalErr != nil || received != signal {
			t.Fatalf("signal=%q received=%q err=%v", signal, received, signalErr)
		}
	}
	if got := len(store.events[trace.Start.TraceID]); got != 3 {
		t.Fatalf("events=%d want=3", got)
	}
	if _, err := service.CreateCompatibilitySignal(context.Background(), principal, CompatibilityFeedbackInput{
		SessionID: "session", Query: "question", Signal: "unknown"}); err != ErrInvalidArgument {
		t.Fatalf("invalid signal error=%v", err)
	}
}

func newTestService(t *testing.T) (*Service, *memoryStore) {
	t.Helper()
	store := newMemoryStore()
	service, err := NewService(store, nil)
	if err != nil {
		t.Fatal(err)
	}
	return service, store
}

func createTestTrace(t *testing.T, service *Service, store *memoryStore) string {
	t.Helper()
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	id, err := service.Start(context.Background(), graph.BusinessTraceStart{TraceID: "trace-1", RequestID: "request-1",
		ResponseID: "response-1", SessionID: "session-1", UserID: "user-1", Query: "policy?",
		StructuredInput: graph.StructuredInput{Metadata: map[string]string{"authorization": "Bearer secret", "safe": "kept"}},
		Principal:       graph.PrincipalSnapshot{SubjectHash: "hash", Role: string(auth.RoleStudent), GlobalScope: true},
		AsOf:            now, StartedAt: now, RetentionUntil: now.Add(DefaultTraceRetention), Mode: graph.ExecutionModeOnline,
		StrategyVersions: graph.DefaultStrategyVersions()})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := sampleTrace().Snapshot
	if err := service.Complete(context.Background(), id, graph.BusinessTraceCompletion{CompletedAt: now.Add(time.Second),
		Outcome: graph.OutcomeAnswered, Status: "completed", Snapshot: snapshot}); err != nil {
		t.Fatal(err)
	}
	_ = store
	return id
}

func sampleTrace() BusinessTrace {
	return BusinessTrace{Start: graph.BusinessTraceStart{TraceID: "trace-1", ResponseID: "response-1", SessionID: "session-1", UserID: "user-1"},
		Outcome: graph.OutcomeAnswered, Snapshot: graph.BusinessTraceSnapshot{
			Intent:       graph.IntentResult{Type: graph.IntentKnowledgeQuery},
			Route:        &graph.RouteResult{DepartmentIDs: []fact.DepartmentID{fact.DepartmentJWC}},
			Evidence:     []graph.EvidenceTraceItem{{EvidenceID: "EV-good", DocumentID: "doc-1", DepartmentID: fact.DepartmentJWC, Accepted: true}},
			Coverage:     evidence.CoverageReport{Complete: true, Requirements: []evidence.CoverageRequirement{{Key: "answer", Required: true}}, Missing: []string{}},
			Synthesis:    graph.AnswerDraft{Claims: []graph.Claim{{ClaimID: "claim-1", Type: graph.ClaimFactual, EvidenceIDs: []evidence.EvidenceID{"EV-good"}}}},
			Verification: graph.VerificationResult{Outcome: graph.VerificationPass, Passed: true}}}
}

func testPrincipal(userID string) auth.Principal {
	return auth.Principal{UserID: userID, Role: auth.RoleStudent, DepartmentScope: auth.NewDepartmentScope(true, nil)}
}
