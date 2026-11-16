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

func TestReviewAndRetentionWithRealMySQL(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("WATCHOPS_CAMPUS_MYSQL_TEST_DSN is not set; real review/retention test not run")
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
	if err := mysqlmigrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	store, _ := NewMySQLStore(db)
	service, _ := NewService(store, nil)
	review, _ := NewReviewService(store)
	retention, _ := NewRetentionService(store)
	hitl, _ := NewHITLService(store)
	suffix := fmt.Sprint(time.Now().UnixNano())
	userID := "review_admin_" + suffix
	candidateID := "cand_review_" + suffix
	runID := "run_review_" + suffix
	traceID := "ctr_retention_" + suffix
	replayID := "replay_retention_" + suffix
	var releaseID string
	defer func() {
		for _, item := range []struct{ q, id string }{{"DELETE FROM campus_release_candidates WHERE id = ?", releaseID}, {"DELETE FROM campus_replay_cases WHERE id = ?", replayID}, {"DELETE FROM campus_regression_runs WHERE id = ?", runID}, {"DELETE FROM campus_strategy_candidates WHERE id = ?", candidateID}, {"DELETE FROM campus_business_traces WHERE id = ?", traceID}, {"DELETE FROM campus_users WHERE id = ?", userID}} {
			if item.id != "" {
				_, _ = db.Exec(item.q, item.id)
			}
		}
	}()
	now := time.Now().UTC().Truncate(time.Microsecond)
	_, err = db.ExecContext(ctx, `INSERT INTO campus_users (id,username,display_name,password_hash,role,status,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?)`, userID, userID, "Review Admin", "not-used", auth.RoleSystemAdmin, auth.UserActive, now, now)
	if err != nil {
		t.Fatal(err)
	}
	candidate := StrategyCandidate{ID: candidateID, Type: CandidateRetrieval, Version: "v2", ConfigurationRef: "config:v2", Description: "validated", Status: CandidateReviewReady, CreatedAt: now, UpdatedAt: now}
	if err := store.CreateCandidate(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	completed := now
	run := RegressionRun{ID: runID, SuiteName: ReleaseSuite, SuiteVersion: ReleaseSuiteVersion, BaselineVersion: "v1", CandidateID: candidateID, CandidateVersion: "v2", ModelConfig: map[string]string{"model": "real-model-id", "configuration_sha256": strings.Repeat("a", 64)}, Policy: GuardrailPolicy{RequireCandidatePass: true, NoCorrectnessRegression: true}, Status: "completed", TotalCases: 19, Unchanged: 18, Improvements: 1, Passed: true, Metrics: map[string]float64{"candidate_pass_rate": 1, "release_suite_validated": 1}, Latency: map[string]int64{}, StartedAt: now, CompletedAt: &completed}
	if err := store.CreateRegressionRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO campus_regression_jobs
		(id,candidate_id,configuration_sha256,status,run_id,created_at,updated_at)
		VALUES (?,?,?,'completed',?,?,?)`, "job_"+candidateID, candidateID, strings.Repeat("a", 64), runID, now, now); err != nil {
		t.Fatal(err)
	}
	admin := auth.Principal{UserID: userID, Role: auth.RoleSystemAdmin, IsSystemAdmin: true}
	release, err := review.Approve(ctx, admin, candidateID, runID)
	if err != nil {
		t.Fatal(err)
	}
	releaseID = release.ID
	persisted, err := store.GetReleaseCandidate(ctx, releaseID)
	if err != nil || persisted.RegressionRunID != runID || persisted.ModelConfiguration["model"] != "real-model-id" {
		t.Fatalf("release=%#v err=%v", persisted, err)
	}
	_, err = service.Start(ctx, graph.BusinessTraceStart{TraceID: traceID, RequestID: "request_" + suffix, ResponseID: "response_" + suffix, SessionID: "session_" + suffix, UserID: userID, Query: "expired query", Principal: graph.PrincipalSnapshot{Role: string(auth.RoleSystemAdmin), GlobalScope: true}, AsOf: now, Mode: graph.ExecutionModeOnline, StartedAt: now.Add(-48 * time.Hour), RetentionUntil: now.Add(-time.Hour), StrategyVersions: graph.DefaultStrategyVersions()})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Complete(ctx, traceID, graph.BusinessTraceCompletion{CompletedAt: now.Add(-47 * time.Hour), Status: "completed", Outcome: graph.OutcomeAnswered, Snapshot: graph.BusinessTraceSnapshot{StrategyVersions: graph.DefaultStrategyVersions()}}); err != nil {
		t.Fatal(err)
	}
	hitlCase, err := hitl.CreateFromResult(ctx, admin, graph.CampusFinalResult{TraceID: traceID,
		SessionID: "session_" + suffix, Outcome: graph.OutcomeHITL, DepartmentIDs: []fact.DepartmentID{fact.DepartmentJWC},
		HITL: &graph.HITLResult{Reason: "evidence_conflict", RelevantEvidenceIDs: []evidence.EvidenceID{"EV-real"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := hitl.Review(ctx, admin, hitlCase.ID, HITLApproved); err != nil {
		t.Fatal(err)
	}
	if err := hitl.Resolve(ctx, admin, hitlCase.ID); err != nil {
		t.Fatal(err)
	}
	persistedHITL, err := hitl.Get(ctx, admin, hitlCase.ID)
	if err != nil || persistedHITL.Status != HITLResolved || persistedHITL.TraceID != traceID {
		t.Fatalf("HITL=%#v err=%v", persistedHITL, err)
	}
	if err := store.CreateReplayCase(ctx, ReplayCase{ID: replayID, SuiteName: "retained-approved", SourceTraceID: traceID, Status: ReplayApproved, Policy: ReplayCurrentPolicy, Query: "safe", Principal: admin, AsOf: now, Expectations: ReplayExpectations{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	dry, err := retention.Cleanup(ctx, now, 10, true)
	if err != nil || dry.Eligible < 1 || dry.Deleted != 0 {
		t.Fatalf("dry=%#v err=%v", dry, err)
	}
	live, err := retention.Cleanup(ctx, now, 10, false)
	if err != nil || live.Deleted < 1 {
		t.Fatalf("live=%#v err=%v", live, err)
	}
	var source sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT source_trace_id FROM campus_replay_cases WHERE id = ?`, replayID).Scan(&source); err != nil || source.Valid {
		t.Fatalf("retained replay source=%#v err=%v", source, err)
	}
}
