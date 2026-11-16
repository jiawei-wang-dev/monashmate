package portal

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	migrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
)

type automationExecutor func(context.Context, graph.Request) (graph.CampusFinalResult, error)

func (f automationExecutor) Run(ctx context.Context, request graph.Request) (graph.CampusFinalResult, error) {
	return f(ctx, request)
}

func TestAutomationThresholdAndRestartWithMySQL(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_AUTOMATION_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated MySQL automation test DSN not set")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasPrefix(cfg.DBName, "monashmate_automation_test_") {
		t.Fatal("automation requires a dedicated monashmate_automation_test_ database")
	}
	cfg.ParseTime = true
	db, err := sql.Open("mysql", cfg.FormatDSN())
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
	store, err := learning.NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	dept := fact.DepartmentID(fact.DepartmentServiceKey(fact.DepartmentJWC))
	now := time.Now().UTC()
	addTrace := func(i int, gap learning.GapType, copies int) {
		t.Helper()
		id := fmt.Sprintf("automation-trace-%d", i)
		start := graph.BusinessTraceStart{TraceID: id, RequestID: id, ResponseID: id, SessionID: id,
			UserID: "automation-user", Query: fmt.Sprintf("Question %d", i), AsOf: now, StartedAt: now,
			RetentionUntil: now.Add(time.Hour), Mode: graph.ExecutionModeOnline,
			Principal: graph.PrincipalSnapshot{Role: string(auth.RoleStudent), GlobalScope: true}}
		if err := store.CreateTrace(ctx, start); err != nil {
			t.Fatal(err)
		}
		if err := store.CompleteTrace(ctx, id, graph.BusinessTraceCompletion{CompletedAt: now, Status: "completed", Outcome: graph.OutcomeAnswered,
			Snapshot: graph.BusinessTraceSnapshot{Route: &graph.RouteResult{DepartmentIDs: []fact.DepartmentID{dept}}}}); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < copies; j++ {
			feedback := learning.Feedback{ID: fmt.Sprintf("%s-%d", id, j), UserID: start.UserID, SessionID: id, CreatedAt: now,
				FeedbackInput: learning.FeedbackInput{TraceID: id, ResponseID: id, Type: learning.FeedbackNotHelpful}}
			if err := store.CreateFeedback(ctx, feedback, []learning.Attribution{{Gap: gap, Primary: true}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	executions := 0
	newService := func() *Service {
		t.Helper()
		portal, err := New(db, config.Default())
		if err != nil {
			t.Fatal(err)
		}
		portal.SetReplayExecutor(automationExecutor(func(_ context.Context, request graph.Request) (graph.CampusFinalResult, error) {
			executions++
			return graph.CampusFinalResult{Outcome: graph.OutcomeAnswered, DepartmentIDs: []fact.DepartmentID{dept},
				Citations: []graph.Citation{{EvidenceID: "source", DocumentID: "policy", DepartmentID: dept}}}, nil
		}))
		return portal
	}
	count := func(query string) int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	tick := func(service *Service) {
		t.Helper()
		if err := service.learningTick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	addTrace(1, learning.GapGeneration, 2)
	addTrace(2, learning.GapGeneration, 1)
	addTrace(3, learning.GapRetrieval, 1)
	tick(newService())
	if count("SELECT COUNT(*) FROM campus_strategy_candidates") != 0 {
		t.Fatal("duplicates or the wrong gap reached the threshold")
	}
	addTrace(4, learning.GapGeneration, 1)
	tick(newService())
	tick(newService())
	if candidates, drafts := count("SELECT COUNT(*) FROM campus_strategy_candidates"), count("SELECT COUNT(*) FROM campus_replay_cases"); candidates != 1 || drafts != 3 {
		t.Fatalf("expected one candidate and three distinct drafts; got %d, %d", candidates, drafts)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO campus_learning_notes (target_id,action,actor_id,reason)
		VALUES ('automation-trace-4-0','classify','admin','knowledge')`); err != nil {
		t.Fatal(err)
	}
	clusters, err := newService().feedbackClusters(ctx, now.Add(-time.Hour))
	if err != nil || len(clusters) != 0 {
		t.Fatalf("manual knowledge classification ignored: %v %v", clusters, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO campus_learning_notes (target_id,action,actor_id,reason)
		VALUES ('automation-trace-3-0','classify','admin','answer')`); err != nil {
		t.Fatal(err)
	}
	clusters, err = newService().feedbackClusters(ctx, now.Add(-time.Hour))
	if err != nil || len(clusters) != 1 {
		t.Fatalf("manual answer classification ignored: %v %v", clusters, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE campus_replay_cases SET status='approved',
		expectations=JSON_OBJECT('outcome','answered','departments',JSON_ARRAY(?),'document_ids',JSON_ARRAY('policy'))
		ORDER BY id LIMIT 2`, dept); err != nil {
		t.Fatal(err)
	}
	tick(newService())
	tick(newService())
	if executions != 4 || count("SELECT COUNT(*) FROM campus_regression_runs WHERE status='completed'") != 1 ||
		count("SELECT COUNT(*) FROM campus_strategy_candidates WHERE status='candidate'") != 1 {
		t.Fatalf("automatic diagnostic was repeated or promoted; executions=%d", executions)
	}
}
