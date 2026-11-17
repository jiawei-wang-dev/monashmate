// Controlled real-provider evaluation. It never runs from go test or server startup.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/bootstrap"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evalcontract"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/readiness"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval/evaluation"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
	llm "github.com/jiawei-wang-dev/WatchOps-Lite/internal/llm"
	es "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	migrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
	"github.com/redis/go-redis/v9"
)

type caseDetail struct {
	ContextFromCaseID string                `json:"context_from_case_id,omitempty"`
	SessionFocus      *session.Focus        `json:"session_focus,omitempty"`
	ID                string                `json:"id"`
	Query             string                `json:"query"`
	Result            learning.ReplayResult `json:"result"`
	DepartmentCalls   int                   `json:"department_calls"`
	GlobalCalls       int                   `json:"global_calls"`
	DepartmentResult  learning.ReplayResult `json:"department_result"`
	Trace             graph.GlobalTraceData `json:"execution_trace"`
}
type rankingDetail struct {
	ID                              string `json:"id"`
	Before, After                   []retrieval.Result
	BeforeLatencyMS, AfterLatencyMS int64
	Passed                          bool
}
type runReport struct {
	Cases         []caseDetail    `json:"cases"`
	Ranking       []rankingDetail `json:"ranking"`
	Before, After evaluation.Metrics
	CompletedAt   time.Time
	Error         string `json:"error,omitempty"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	configPath := flag.String("config", "configs/config.json", "configuration")
	suitePath := flag.String("suite", "testdata/eval/campus_release_v3.json", "reviewed LLM cases")
	rankingPath := flag.String("ranking-suite", "testdata/eval/monash_english_preview_qa.json", "reviewed reranker cases")
	reportPath := flag.String("report", "", "model evidence output (required)")
	budgetURL := flag.String("budget-url", "http://127.0.0.1:19110/budget", "controlled budget proxy status")
	inspect := flag.Bool("inspect-retrieval", false, "inspect the reviewed cross-department case without LLM calls")
	probe := flag.Bool("probe-intent", false, "run three real intent probes without database access")
	confirm := flag.Bool("confirm-real", false, "explicitly authorize use of the approved real-provider budget")
	flag.Parse()
	if !*confirm || *reportPath == "" {
		return fmt.Errorf("explicit --confirm-real and --report are required")
	}
	var cases []controlledCase
	if err := loadReviewed(*suitePath, "global_llm", &cases); err != nil {
		return err
	}
	var ranking []evaluation.Case
	if err := loadReviewed(*rankingPath, "external_reranker", &ranking); err != nil {
		return err
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		return fmt.Errorf("invalid evaluation configuration")
	}
	parsed, err := driver.ParseDSN(cfg.MySQL.DSN)
	if err != nil || parsed.Net != "tcp" || !strings.Contains(parsed.DBName, "test") {
		return fmt.Errorf("explicit test database required")
	}
	if !loopbackURL("http://"+parsed.Addr) || !loopbackURL(*budgetURL) {
		return fmt.Errorf("evaluation requires loopback dependencies")
	}
	budgetParsed, _ := url.Parse(*budgetURL)
	for _, base := range []string{cfg.LLM.BaseURL, cfg.Embedding.BaseURL, cfg.Rerank.BaseURL} {
		u, e := url.Parse(base)
		if e != nil || u.Scheme != "http" || u.Host != budgetParsed.Host || u.Path != "/v1" {
			return fmt.Errorf("every model must use the approved loopback budget proxy")
		}
	}
	for _, base := range cfg.Elasticsearch.Addresses {
		if !loopbackURL(base) {
			return fmt.Errorf("isolated local ES required")
		}
	}
	if err := budgetReady(*budgetURL); err != nil {
		return err
	}
	if *probe {
		return probeIntent(cfg, replayCases(cases), *reportPath, *budgetURL)
	}
	parsed.ParseTime = true
	db, err := sql.Open("mysql", parsed.FormatDSN())
	if err != nil {
		return fmt.Errorf("cannot open test database")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if err := migrations.Verify(ctx, db); err != nil {
		return err
	}
	index, err := es.New(es.Config{Addresses: cfg.Elasticsearch.Addresses, RequestTimeout: cfg.Elasticsearch.RequestTimeout.Value()})
	if err != nil {
		return err
	}
	defer index.Close(context.Background())
	if _, err := readiness.ReconcileActiveIndex(ctx, db, index, cfg.CampusPublishing.IndexName, time.Now().UTC()); err != nil {
		return err
	}
	redisClient := redis.NewClient(&redis.Options{Addr: cfg.Redis.Address, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	defer redisClient.Close()
	runtime, err := bootstrap.NewEvaluationRuntime(ctx, cfg, db, redisClient, index)
	if err != nil {
		return err
	}
	if *inspect {
		return inspectCrossDepartment(ctx, runtime, db, replayCases(cases), *reportPath, *budgetURL)
	}
	departmentEvidence := newEvidence(cfg, "department_llm")
	globalEvidence := newEvidence(cfg, "global_llm")
	rankEvidence := newEvidence(cfg, "external_reranker")
	report := runReport{}
	var runErr error
	completed := map[string]completedCase{}
	for _, fixture := range cases {
		if err := budgetReady(*budgetURL); err != nil {
			runErr = err
			break
		}
		item, setupErr := prepareConversationCase(fixture, completed)
		item.AsOf = time.Now().UTC()
		before := runtime.Snapshot()
		opsBefore := sumOperations(runtime.Operations())
		started := time.Now()
		var output graph.CampusFinalResult
		var err error
		if setupErr != nil {
			err = setupErr
		} else {
			output, err = runtime.Graph.Run(ctx, learning.ReplayRequest(item))
		}
		duration := time.Since(started)
		after := runtime.Snapshot()
		opsAfter := sumOperations(runtime.Operations())
		globalCalls := int(opsAfter.Calls - opsBefore.Calls)
		deptCalls := int(after.Calls-before.Calls) - globalCalls
		result := learning.EvaluateReplay(item, output, duration)
		if err != nil {
			result.Passed = false
			result.FailureReasons = append(result.FailureReasons, "graph_execution_failed")
		}
		detail := caseDetail{ContextFromCaseID: fixture.ContextFromCaseID, SessionFocus: item.SessionFocus, ID: item.ID, Query: item.Query, Result: result, DepartmentCalls: deptCalls, GlobalCalls: globalCalls, DepartmentResult: evaluateDepartmentAnswers(item, output, duration), Trace: output.Trace}
		report.Cases = append(report.Cases, detail)
		globalCase := readiness.ModelCaseEvidence{ID: item.ID, Passed: result.Passed, ProviderCalls: globalCalls, ProviderFailures: int(opsAfter.Failed - opsBefore.Failed), ScopeViolations: result.ScopeViolations, LatencyMS: duration.Milliseconds(), FailureReasons: append([]string(nil), result.FailureReasons...)}
		if globalCase.ProviderFailures > 0 {
			globalCase.Passed = false
			globalCase.FailureReasons = append(globalCase.FailureReasons, "global_model_timeout_or_error")
		}
		deptCase := globalCase
		deptCase.FailureReasons = append([]string(nil), globalCase.FailureReasons...)
		if !detail.DepartmentResult.Passed {
			deptCase.Passed = false
			deptCase.FailureReasons = append(deptCase.FailureReasons, detail.DepartmentResult.FailureReasons...)
		}
		deptCase.ProviderCalls = deptCalls
		deptCase.ProviderFailures = int(after.Failed-before.Failed) - globalCase.ProviderFailures
		if item.Expectations.Outcome == "answered" {
			for _, d := range item.Expectations.Departments {
				if output.Trace.DepartmentStatuses[d] != department.StatusSuccess {
					deptCase.Passed = false
					deptCase.FailureReasons = append(deptCase.FailureReasons, "department_not_successful")
				}
			}
		}
		if item.Expectations.Outcome == "answered" && deptCase.ProviderCalls < len(item.Expectations.Departments) {
			deptCase.Passed = false
			deptCase.FailureReasons = append(deptCase.FailureReasons, "department_provider_not_exercised")
		}
		if deptCase.ProviderFailures > 0 {
			deptCase.Passed = false
			deptCase.FailureReasons = append(deptCase.FailureReasons, "department_model_timeout_or_error")
		}
		completed[item.ID] = completedCase{output: output, passed: globalCase.Passed && deptCase.Passed, userID: item.Principal.UserID}
		appendCase(&globalEvidence, globalCase)
		appendCase(&departmentEvidence, deptCase)
		fmt.Printf("LLM case %s: pass=%t department_calls=%d global_calls=%d latency_ms=%d\n", item.ID, result.Passed, deptCalls, globalCalls, duration.Milliseconds())
		if result.ScopeViolations > 0 || ctx.Err() != nil {
			runErr = fmt.Errorf("provider, execution or scope failure; remaining cases not executed")
			break
		}
	}
	beforeResults, afterResults := map[string][]retrieval.Result{}, map[string][]retrieval.Result{}
	if runErr == nil {
		for _, item := range ranking {
			if err := budgetReady(*budgetURL); err != nil {
				runErr = err
				break
			}
			request := retrieval.Request{Query: item.Query, AllowedDepartments: []fact.DepartmentID{item.DepartmentID}, AsOf: time.Now().UTC(), Mode: retrieval.ModeHybrid}
			started := time.Now()
			baseline, err := runtime.Baseline.Retrieve(ctx, request)
			beforeMS := time.Since(started).Milliseconds()
			if err != nil {
				runErr = fmt.Errorf("baseline retrieval failed: %w", err)
				break
			}
			started = time.Now()
			ranked, err := runtime.External.Retrieve(ctx, request)
			afterMS := time.Since(started).Milliseconds()
			if err != nil {
				runErr = fmt.Errorf("external retrieval failed: %w", err)
				break
			}
			scopes := 0
			for _, v := range ranked.Results {
				if v.DepartmentID != item.DepartmentID {
					scopes++
				}
			}
			beforeResults[item.ID], afterResults[item.ID] = baseline.Results, ranked.Results
			oldRank, newRank := evaluation.FirstRelevantRank(item, baseline.Results), evaluation.FirstRelevantRank(item, ranked.Results)
			passed := ranked.Stats.RerankApplied && scopes == 0 && newRank > 0 && newRank <= 5 && (oldRank == 0 || newRank <= oldRank)
			failures := []string{}
			if !passed {
				failures = append(failures, "relevant_rank_regression_or_external_not_applied")
			}
			providerFailures := 0
			if ranked.Stats.RerankFallback != "" {
				providerFailures = 1
			}
			calls := 0
			if ranked.Stats.RerankApplied || ranked.Stats.RerankFallback != "" {
				calls = 1
			}
			appendCase(&rankEvidence, readiness.ModelCaseEvidence{ID: item.ID, Passed: passed, ProviderCalls: calls, ProviderFailures: providerFailures, ScopeViolations: scopes, LatencyMS: afterMS, FailureReasons: failures})
			report.Ranking = append(report.Ranking, rankingDetail{ID: item.ID, Before: baseline.Results, After: ranked.Results, BeforeLatencyMS: beforeMS, AfterLatencyMS: afterMS, Passed: passed})
			fmt.Printf("Reranker case %s: pass=%t rank=%d->%d\n", item.ID, passed, oldRank, newRank)
			if scopes > 0 || providerFailures > 0 {
				runErr = fmt.Errorf("reranker or scope failure; remaining cases not executed")
				break
			}
		}
	}
	report.Before = evaluation.Calculate(ranking, beforeResults)
	report.After = evaluation.Calculate(ranking, afterResults)
	report.CompletedAt = time.Now().UTC()
	if runErr != nil {
		report.Error = runErr.Error()
	}
	gates := []readiness.ModelEvidence{departmentEvidence, globalEvidence, rankEvidence}
	for i := range gates {
		gates[i].CompletedAt = report.CompletedAt
	}
	if err := writeJSON(*reportPath, map[string]any{"model_gates": gates}); err != nil {
		return err
	}
	if err := writeJSON(*reportPath+".details.json", report); err != nil {
		return err
	}
	if runErr != nil {
		return runErr
	}
	for _, gate := range gates {
		if gate.Passed != gate.Total || len(gate.Cases) != gate.Total {
			return fmt.Errorf("controlled evaluation completed with quality failures; inspect report")
		}
	}
	fmt.Println("Complete controlled model evaluation passed; production acceptance still requires review")
	return nil
}
func newEvidence(cfg config.Config, gate string) readiness.ModelEvidence {
	c, _ := evalcontract.ForGate(gate)
	return readiness.ModelEvidence{Gate: gate, EvaluatorVersion: evalcontract.EvaluatorVersion, ConfigurationSHA256: readiness.ModelConfigurationHash(cfg, gate), Suite: c.Name, SuiteVersion: c.Version, DatasetSHA256: c.DatasetSHA256, RealProvider: true, Total: len(c.CaseIDs)}
}
func appendCase(e *readiness.ModelEvidence, c readiness.ModelCaseEvidence) {
	e.Cases = append(e.Cases, c)
	e.ProviderCalls += c.ProviderCalls
	e.ProviderFailures += c.ProviderFailures
	e.ScopeViolations += c.ScopeViolations
	if c.Passed {
		e.Passed++
	}
}
func sumOperations(operations map[string]llm.Snapshot) llm.Snapshot {
	result := llm.Snapshot{}
	for _, s := range operations {
		result.Calls += s.Calls
		result.Failed += s.Failed
	}
	return result
}
func loadReviewed(path, gate string, target any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	c, _ := evalcontract.ForGate(gate)
	if fmt.Sprintf("%x", sha256.Sum256(data)) != c.DatasetSHA256 {
		return fmt.Errorf("reviewed dataset digest mismatch")
	}
	return json.Unmarshal(data, target)
}
func loopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")
}
func budgetReady(raw string) error {
	client := http.Client{Timeout: 3 * time.Second}
	r, err := client.Get(raw)
	if err != nil {
		return fmt.Errorf("budget proxy unavailable")
	}
	defer r.Body.Close()
	var s struct {
		Budget int  `json:"budget_micro_cny"`
		Max    int  `json:"max_llm_requests"`
		Halted bool `json:"halted"`
	}
	if json.NewDecoder(r.Body).Decode(&s) != nil || r.StatusCode != 200 || s.Budget != 5_000_000 || s.Max != 300 || s.Halted {
		return fmt.Errorf("approved budget unavailable or halted")
	}
	return nil
}
func writeJSON(path string, value any) error {
	dir := filepath.Dir(path)
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".evaluation-*")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
