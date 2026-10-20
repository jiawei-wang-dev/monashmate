package learning

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	internalmysql "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	mysqlmigrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
)

func TestLearningLifecycleWithRealMySQL(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("WATCHOPS_CAMPUS_MYSQL_TEST_DSN is not set; real Campus learning test not run")
	}
	configuration, err := internalmysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(configuration.DBName), "test") {
		t.Fatalf("database %q must contain test", configuration.DBName)
	}
	configuration.ParseTime = true
	db, err := sql.Open("mysql", configuration.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := mysqlmigrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	store, err := NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, nil)
	if err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	traceID := "ctr_mysql_" + suffix
	var feedbackID, candidateID, replayID, runID string
	defer func() { cleanupLearningIntegration(db, runID, replayID, candidateID, feedbackID, traceID) }()
	now := time.Now().UTC().Truncate(time.Microsecond)
	created, err := service.Start(ctx, graph.BusinessTraceStart{TraceID: traceID, RequestID: "req_" + suffix,
		ResponseID: "resp_" + suffix, SessionID: "session_" + suffix, UserID: "user_" + suffix, Query: "policy?",
		Principal: graph.PrincipalSnapshot{SubjectHash: "safe-hash", Role: string(auth.RoleStudent), GlobalScope: true},
		AsOf:      now, Mode: graph.ExecutionModeOnline, StartedAt: now, RetentionUntil: now.Add(DefaultTraceRetention), StrategyVersions: graph.DefaultStrategyVersions()})
	if err != nil || created != traceID {
		t.Fatalf("Start() = %q / %v", created, err)
	}
	if err := service.Append(ctx, traceID, graph.BusinessTraceEvent{Type: graph.EventIntentCompleted, Timestamp: now.Add(time.Millisecond), Outcome: "proceed", Payload: graph.IntentEventPayload{Intent: graph.IntentResult{Type: graph.IntentKnowledgeQuery}}}); err != nil {
		t.Fatal(err)
	}
	snapshot := sampleTrace().Snapshot
	snapshot.Finalize = graph.FinalizeEventPayload{Outcome: graph.OutcomeAnswered, DisplayMapping: map[string]evidence.EvidenceID{"E1": "EV-good"}, EvidenceIDs: []evidence.EvidenceID{"EV-good"}}
	if err := service.Complete(ctx, traceID, graph.BusinessTraceCompletion{CompletedAt: now.Add(time.Second), Outcome: graph.OutcomeAnswered, Status: "completed", Snapshot: snapshot}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetTrace(ctx, traceID)
	if err != nil || loaded.Outcome != graph.OutcomeAnswered || loaded.Snapshot.Finalize.DisplayMapping["E1"] != "EV-good" {
		t.Fatalf("trace = %#v / %v", loaded, err)
	}
	events, err := store.ListTraceEvents(ctx, traceID)
	if err != nil || len(events) != 2 || events[0].Type != graph.EventTraceStarted {
		t.Fatalf("events = %#v / %v", events, err)
	}
	principal := auth.Principal{UserID: "user_" + suffix, Role: auth.RoleStudent, DepartmentScope: auth.NewDepartmentScope(true, nil)}
	feedback, attributions, err := service.CreateFeedback(ctx, principal, FeedbackInput{TraceID: traceID, ResponseID: "resp_" + suffix, Type: FeedbackNotHelpful, Reason: ReasonIncorrect, EvidenceIDs: []evidence.EvidenceID{"EV-good"}, ClaimIDs: []string{"claim-1"}}, AttributionSignals{GeneratedClaimWrong: true})
	if err != nil || len(attributions) != 1 {
		t.Fatalf("feedback = %#v / %#v / %v", feedback, attributions, err)
	}
	feedbackID = feedback.ID
	candidate, err := service.CreateCandidateFromFeedback(ctx, principal, feedback.ID, "synthesis-v2", "config:test", "fix grounded synthesis")
	if err != nil {
		t.Fatal(err)
	}
	candidateID = candidate.ID
	replayCase, err := service.CreateReplayFromTrace(ctx, principal, traceID, "campus-core-integration", ReplayCurrentPolicy)
	if err != nil {
		t.Fatal(err)
	}
	replayID = replayCase.ID
	admin := auth.Principal{UserID: "admin", Role: auth.RoleSystemAdmin, IsSystemAdmin: true}
	if err := service.UpdateReplayStatus(ctx, admin, replayID, ReplayApproved); err != nil {
		t.Fatal(err)
	}
	executor := graphExecutorFunc(func(context.Context, graph.Request) (graph.CampusFinalResult, error) {
		result := replayOutput(graph.OutcomeAnswered, graph.VerificationPass, []fact.DepartmentID{fact.DepartmentJWC}, fact.DepartmentJWC, "EV-good", true)
		result.Citations[0].DocumentID = "doc-1"
		result.Trace.Requirements = []evidence.CoverageRequirement{{Key: "answer"}}
		return result, nil
	})
	run, results, err := service.RunRegression(ctx, RegressionRequest{SuiteName: "campus-core-integration", SuiteVersion: "v1", BaselineVersion: "base", CandidateID: candidateID, CandidateVersion: "synthesis-v2", Baseline: executor, Candidate: executor, Policy: GuardrailPolicy{NoCorrectnessRegression: true, CitationMustNotDrop: true, CoverageMustNotDrop: true, MaxScopeViolations: 0, MaxToolCalls: 3}})
	if err != nil || !run.Passed || len(results) != 1 {
		t.Fatalf("regression = %#v / %#v / %v", run, results, err)
	}
	runID = run.ID
	persisted, persistedResults, err := store.GetRegressionRun(ctx, run.ID)
	if err != nil || !persisted.Passed || len(persistedResults) != 1 {
		t.Fatalf("persisted regression = %#v / %d / %v", persisted, len(persistedResults), err)
	}
}

func cleanupLearningIntegration(db *sql.DB, runID, replayID, candidateID, feedbackID, traceID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, item := range []struct{ query, id string }{{"DELETE FROM campus_regression_results WHERE run_id = ?", runID}, {"DELETE FROM campus_regression_runs WHERE id = ?", runID}, {"DELETE FROM campus_replay_cases WHERE id = ?", replayID}, {"DELETE FROM campus_strategy_candidates WHERE id = ?", candidateID}, {"DELETE FROM campus_feedback_attributions WHERE feedback_id = ?", feedbackID}, {"DELETE FROM campus_feedback WHERE id = ?", feedbackID}, {"DELETE FROM campus_business_trace_events WHERE trace_id = ?", traceID}, {"DELETE FROM campus_business_traces WHERE id = ?", traceID}} {
		if item.id != "" {
			_, _ = db.ExecContext(ctx, item.query, item.id)
		}
	}
}
