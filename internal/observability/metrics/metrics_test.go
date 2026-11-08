package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCollectorExposesRecordedMetrics(t *testing.T) {
	collector := New()
	SetDefault(collector)
	t.Cleanup(func() { SetDefault(nil) })

	ObserveHTTPRequest("GET", "/healthz", "200", 10*time.Millisecond)
	AddHTTPInFlight(1)
	ObserveLLM("openai_compatible", "test-model", "success", 12*time.Millisecond, 8, 2)
	SetReadinessCheck("mysql_ping", true)
	ObserveChat(true, 20*time.Millisecond)
	ObserveTool("query_logs", "", 30*time.Millisecond)
	ObserveTool("query_logs", "TOOL_TIMEOUT", 40*time.Millisecond)
	ObserveRAGSearch("hybrid", 50*time.Millisecond)
	IncSessionMemoryUnavailable()
	IncAgentFallback("llm_unavailable")
	IncSummaryFallback("parse")
	IncEvalRun("completed")
	SetCampusOutbox("pending", 2)
	SetCampusStreamPending(3)
	ObserveCampusIndexTask("success")
	IncCampusIndexRetry()
	ObserveCampusESBulk(true, 4, 60*time.Millisecond)
	ObserveCampusActivation(true)
	ObserveCampusRetrieval("hybrid", 2, 2, 2, 0, 2, 0, time.Millisecond, 3*time.Millisecond)
	ObserveCampusEvidence(5, 3, 2, 2, false, 1, 15*time.Millisecond)
	ObserveCampusSessionLoad("hit", time.Millisecond)
	ObserveCampusSessionConflict()
	ObserveCampusMemoryQuery("success", 3, 1, 2*time.Millisecond)
	ObserveCampusContext(100, 80, map[string]int{"organization": 2}, true, time.Millisecond)
	ObserveCampusDepartment("partial", "no_progress", 2, 2, 1, false, false, time.Millisecond)
	ObserveCampusDepartmentFanout("partial", 1, time.Millisecond)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/metrics", nil)
	collector.Handler().ServeHTTP(recorder, request)

	if recorder.Code != 200 {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}
	for _, expected := range []string{
		`watchops_http_requests_total{method="GET",route="/healthz",status="200"} 1`,
		`watchops_http_requests_in_flight 1`,
		`watchops_llm_requests_total{model="test-model",provider="openai_compatible",status="success"} 1`,
		`watchops_llm_tokens_total{model="test-model",provider="openai_compatible",type="prompt"} 8`,
		`watchops_readiness_check{check="mysql_ping"} 1`,
		`watchops_chat_requests_total{status="success"} 1`,
		`watchops_tool_calls_total{status="success",tool="query_logs"} 1`,
		`watchops_tool_errors_total{error_code="TOOL_TIMEOUT",tool="query_logs"} 1`,
		`watchops_session_memory_unavailable_total 1`,
		`watchops_agent_fallback_total{reason="llm_unavailable"} 1`,
		`watchops_summary_fallback_total{reason="parse"} 1`,
		`watchops_eval_runs_total{status="completed"} 1`,
		`watchops_campus_outbox_events{status="pending"} 2`,
		`watchops_campus_index_stream_pending 3`,
		`watchops_campus_index_tasks_total{status="success"} 1`,
		`watchops_campus_index_retries_total 1`,
		`watchops_campus_chunks_indexed_total 4`,
		`watchops_campus_activation_total{status="success"} 1`,
		`watchops_campus_retrieval_outcomes_total{mode="hybrid",outcome="empty"} 1`,
		`watchops_campus_evidence_coverage_total{status="partial"} 1`,
		`watchops_campus_evidence_candidates_count{stage="allowlist"} 1`,
		`watchops_campus_session_conflicts_total 1`,
		`watchops_campus_memory_candidates_count{stage="filtered"} 1`,
		`watchops_campus_context_trimmed_total{type="organization"} 2`,
		`watchops_campus_context_degraded_total 1`,
		`watchops_campus_department_runs_total{status="partial"} 1`,
		`watchops_campus_department_stops_total{reason="no_progress"} 1`,
		`watchops_campus_department_fanout_total{status="partial"} 1`,
	} {
		if !strings.Contains(recorder.Body.String(), expected) {
			t.Errorf("metrics output does not contain %q", expected)
		}
	}
}

func TestDisabledDefaultIsNoOp(t *testing.T) {
	SetDefault(nil)
	ObserveHTTPRequest("GET", "/healthz", "200", time.Millisecond)
	AddHTTPInFlight(1)
	ObserveLLM("openai_compatible", "model", "error", time.Millisecond, 0, 0)
	SetReadinessCheck("mysql", false)
	ObserveChat(false, time.Millisecond)
	ObserveTool("query_logs", "TOOL_INTERNAL", time.Millisecond)
	ObserveRAGSearch("bm25", time.Millisecond)
	IncSessionMemoryUnavailable()
	IncAgentFallback("test")
	IncSummaryFallback("test")
	IncEvalRun("failed")
	SetCampusOutbox("failed", 1)
	SetCampusStreamPending(1)
	ObserveCampusIndexTask("failed")
	IncCampusIndexRetry()
	ObserveCampusESBulk(false, 1, time.Millisecond)
	ObserveCampusActivation(false)
	ObserveCampusEvidence(0, 0, 0, 0, true, 0, time.Millisecond)
	ObserveCampusSessionLoad("miss", time.Millisecond)
	ObserveCampusSessionConflict()
	ObserveCampusMemoryQuery("error", 0, 0, time.Millisecond)
	ObserveCampusContext(0, 0, nil, false, time.Millisecond)
}
