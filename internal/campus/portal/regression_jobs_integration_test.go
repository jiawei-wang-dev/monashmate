package portal

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	migrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
)

func TestRegressionJobsRecoverAndSerializeWithMySQL(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_AUTOMATION_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated MySQL automation test DSN not set")
	}
	driver, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasPrefix(driver.DBName, "monashmate_automation_test_") {
		t.Fatal("dedicated disposable database required")
	}
	driver.ParseTime = true
	db, err := sql.Open("mysql", driver.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Include the complete fresh-schema migration and recovery workflow in this budget.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../testdata/eval/campus_release_v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []learning.ReplayCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if err := learning.InstallReleaseSuite(ctx, db, cases); err != nil {
		t.Fatal(err)
	}
	store, _ := learning.NewMySQLStore(db)
	candidate := learning.StrategyCandidate{ID: "job-test-candidate", Type: learning.CandidateSynthesisVerify, Version: "v1",
		ConfigurationRef: excerptStrategy, Status: learning.CandidatePending, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := store.CreateCandidate(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	var executions atomic.Int64
	started := make(chan struct{}, 1)
	proceed := make(chan struct{})
	executor := automationExecutor(func(ctx context.Context, request graph.Request) (graph.CampusFinalResult, error) {
		executions.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-proceed:
		case <-ctx.Done():
			return graph.CampusFinalResult{}, ctx.Err()
		}
		var item learning.ReplayCase
		for _, v := range cases {
			if "replay:"+v.ID == request.RequestID {
				item = v
				break
			}
		}
		out := graph.CampusFinalResult{Answer: strings.Join(item.Expectations.RequiredFacts, " "), Outcome: item.Expectations.Outcome, DepartmentIDs: item.Expectations.Departments}
		out.Verification.Outcome = item.Expectations.Verification
		for i, title := range item.Expectations.DocumentTitles {
			out.Citations = append(out.Citations, graph.Citation{EvidenceID: evidence.EvidenceID(fmt.Sprintf("E%d", i)), DocumentTitle: title, DepartmentID: item.Expectations.Departments[i]})
		}
		if item.Expectations.PermissionDenied {
			out.Route = &graph.RouteResult{Rejected: []graph.RouteRejection{{DepartmentID: item.StructuredInput.RequestedDepartments[0], Reason: "principal_scope_denied"}}}
		}
		if item.ID == "release-v2-transcript" && !request.Replay.UseEvidenceExcerpts {
			out.Outcome = graph.OutcomeLimited
		}
		return out, nil
	})
	newService := func() *Service {
		s, err := New(db, config.Default())
		if err != nil {
			t.Fatal(err)
		}
		s.SetReplayExecutor(executor)
		return s
	}
	first, second := newService(), newService()
	var jobs [2]RegressionJob
	var errs [2]error
	var wg sync.WaitGroup
	for i, s := range []*Service{first, second} {
		wg.Add(1)
		go func(i int, s *Service) { defer wg.Done(); jobs[i], errs[i] = s.enqueueRegression(ctx, candidate) }(i, s)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || jobs[0].ID != jobs[1].ID {
		t.Fatalf("enqueue not deduplicated: %v %v", jobs, errs)
	}
	// Simulate a process that exited after claiming a job.
	if _, err := db.ExecContext(ctx, "UPDATE campus_regression_jobs SET status='running',attempts=1 WHERE id=?", jobs[0].ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- first.regressionJobTick(ctx) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("job did not start")
	}
	if err := second.regressionJobTick(ctx); err != nil {
		t.Fatal(err)
	}
	if executions.Load() != 1 {
		t.Fatal("two workers executed the job concurrently")
	}
	close(proceed)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var status, runID string
	var attempts int
	if err := db.QueryRowContext(ctx, "SELECT status,attempts,run_id FROM campus_regression_jobs WHERE id=?", jobs[0].ID).Scan(&status, &attempts, &runID); err != nil {
		t.Fatal(err)
	}
	if status != "completed" || attempts != 2 || executions.Load() != int64(len(cases)*2) {
		t.Fatalf("job status=%s attempts=%d executions=%d", status, attempts, executions.Load())
	}
	current, err := store.GetCandidate(ctx, candidate.ID)
	if err != nil || current.Status != learning.CandidateReviewReady {
		t.Fatalf("candidate not atomically promoted: %v %v", current, err)
	}
	run, _, err := store.GetRegressionRun(ctx, runID)
	if err != nil || !learning.ReleaseEligible(run) {
		t.Fatalf("run=%v err=%v", run, err)
	}
	// Recover the gap after atomic completion but before marking the job complete.
	if _, err := db.ExecContext(ctx, "UPDATE campus_regression_jobs SET status='running',run_id=NULL WHERE id=?", jobs[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := newService().regressionJobTick(ctx); err != nil {
		t.Fatal(err)
	}
	if executions.Load() != int64(len(cases)*2) {
		t.Fatal("completed attempt was executed twice")
	}
	// Approval must re-read the persisted result rather than trust a stale successful snapshot.
	if _, err := db.ExecContext(ctx, "UPDATE campus_regression_runs SET passed=FALSE WHERE id=?", runID); err != nil {
		t.Fatal(err)
	}
	if err := store.ApproveCandidate(ctx, current, run, learning.ReleaseCandidate{}); err != learning.ErrReviewConflict {
		t.Fatalf("stale run accepted: %v", err)
	}
	if _, err := first.enqueueRegression(ctx, current); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE campus_regression_jobs SET configuration_sha256=?", strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	if err := newService().regressionJobTick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT status FROM campus_regression_jobs").Scan(&status); err != nil || status != "failed" {
		t.Fatal("configuration drift did not stop execution")
	}
	if executions.Load() != int64(len(cases)*2) {
		t.Fatal("configuration drift called executor")
	}
	if _, err := db.ExecContext(ctx, "UPDATE campus_regression_runs SET passed=TRUE WHERE id=?", runID); err != nil {
		t.Fatal(err)
	}
	admin := auth.Principal{UserID: "admin", Role: auth.RoleSystemAdmin, IsSystemAdmin: true}
	detail, err := first.CandidateRegression(ctx, admin, candidate.ID)
	if err != nil || detail["release_eligible"] != false {
		t.Fatalf("failed job exposed old successful eligibility: %v %v", detail, err)
	}
	newer := run
	newer.ID = "newer-failed-regression"
	newer.Status, newer.Passed = "failed", false
	newer.StartedAt = time.Now().UTC().Add(time.Second)
	if err := store.CreateRegressionRun(ctx, newer); err != nil {
		t.Fatal(err)
	}
	detail, err = first.CandidateRegression(ctx, admin, candidate.ID)
	if err != nil || detail["run"].(*learning.RegressionRun).ID != newer.ID {
		t.Fatal("old passing result hid new failure")
	}
	wrongVersion := run
	wrongVersion.ID = "atomic-rollback-run"
	wrongVersion.Status = "running"
	wrongVersion.CompletedAt = nil
	wrongVersion.CandidateVersion = "nonexistent"
	if err := store.CreateRegressionRun(ctx, wrongVersion); err != nil {
		t.Fatal(err)
	}
	wrongVersion.Status = "completed"
	completed := time.Now().UTC()
	wrongVersion.CompletedAt = &completed
	if err := store.CompleteRegressionRun(ctx, wrongVersion); err == nil {
		t.Fatal("invalid promotion succeeded")
	}
	persisted, _, err := store.GetRegressionRun(ctx, wrongVersion.ID)
	if err != nil || persisted.Status != "running" {
		t.Fatal("failed promotion partially committed completion")
	}

}
