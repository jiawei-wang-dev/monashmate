package metrics

import (
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Collector struct {
	registry                       *prometheus.Registry
	httpRequests                   *prometheus.CounterVec
	httpDuration                   *prometheus.HistogramVec
	httpInFlight                   prometheus.Gauge
	llmRequests                    *prometheus.CounterVec
	llmDuration                    *prometheus.HistogramVec
	llmTokens                      *prometheus.CounterVec
	readinessChecks                *prometheus.GaugeVec
	chatRequests                   *prometheus.CounterVec
	chatDuration                   prometheus.Histogram
	toolCalls                      *prometheus.CounterVec
	toolDuration                   *prometheus.HistogramVec
	toolErrors                     *prometheus.CounterVec
	ragSearchDuration              *prometheus.HistogramVec
	sessionMemoryUnavailable       prometheus.Counter
	agentFallback                  *prometheus.CounterVec
	summaryFallback                *prometheus.CounterVec
	evalRuns                       *prometheus.CounterVec
	campusOutbox                   *prometheus.GaugeVec
	campusStreamPending            prometheus.Gauge
	campusIndexTasks               *prometheus.CounterVec
	campusIndexRetries             prometheus.Counter
	campusESBulkDuration           *prometheus.HistogramVec
	campusChunksIndexed            prometheus.Counter
	campusActivations              *prometheus.CounterVec
	campusRetrievalCandidates      *prometheus.HistogramVec
	campusRetrievalDuration        *prometheus.HistogramVec
	campusRetrievalOutcomes        *prometheus.CounterVec
	campusEvidenceCandidates       *prometheus.HistogramVec
	campusEvidenceCoverage         *prometheus.CounterVec
	campusEvidenceDuration         prometheus.Histogram
	campusSessionLoads             *prometheus.HistogramVec
	campusSessionConflicts         prometheus.Counter
	campusMemoryQueries            *prometheus.HistogramVec
	campusMemoryCandidates         *prometheus.HistogramVec
	campusContextSize              *prometheus.HistogramVec
	campusContextTrimmed           *prometheus.CounterVec
	campusContextDegraded          prometheus.Counter
	campusDepartmentRuns           *prometheus.CounterVec
	campusDepartmentDuration       *prometheus.HistogramVec
	campusDepartmentSteps          prometheus.Histogram
	campusDepartmentTools          *prometheus.HistogramVec
	campusDepartmentCoverage       *prometheus.CounterVec
	campusDepartmentStops          *prometheus.CounterVec
	campusDepartmentFanout         *prometheus.CounterVec
	campusDepartmentFanoutDuration prometheus.Histogram
	campusDepartmentPartial        prometheus.Histogram
	campusGlobalNodes              *prometheus.HistogramVec
	campusGlobalRuns               *prometheus.CounterVec
	campusGlobalDuration           *prometheus.HistogramVec
	campusGlobalVerification       *prometheus.CounterVec
	campusGlobalRetries            prometheus.Histogram
	campusBusinessTraceWrites      *prometheus.CounterVec
	campusFeedback                 *prometheus.CounterVec
	campusAttribution              *prometheus.CounterVec
	campusReplayCases              *prometheus.CounterVec
	campusRegressionCases          *prometheus.CounterVec
	campusRegressionDuration       *prometheus.HistogramVec
	campusCandidateRegressions     prometheus.Counter
	campusRetentionRuns            *prometheus.CounterVec
}

var (
	defaultMu        sync.RWMutex
	defaultCollector *Collector
)

func New() *Collector {
	registry := prometheus.NewRegistry()
	collector := &Collector{
		registry: registry,
		httpRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_http_requests_total",
			Help: "Total number of HTTP requests handled by WatchOps-Lite.",
		}, []string{"method", "route", "status"}),
		httpDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "watchops_http_request_duration_seconds",
			Help:    "WatchOps-Lite HTTP request duration in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		httpInFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "watchops_http_requests_in_flight",
			Help: "Current number of HTTP requests being handled by WatchOps-Lite.",
		}),
		llmRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_llm_requests_total",
			Help: "Total LLM provider requests by bounded provider, model, and outcome.",
		}, []string{"provider", "model", "status"}),
		llmDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "watchops_llm_request_duration_seconds",
			Help:    "LLM provider request duration in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"provider", "model", "status"}),
		llmTokens: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_llm_tokens_total",
			Help: "LLM tokens reported by the provider; cost must be derived from an approved price catalog.",
		}, []string{"provider", "model", "type"}),
		readinessChecks: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "watchops_readiness_check",
			Help: "Latest readiness state for each bounded dependency check (1 ready, 0 not ready).",
		}, []string{"check"}),
		chatRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_chat_requests_total",
			Help: "Total number of WatchOps-Lite chat requests.",
		}, []string{"status"}),
		chatDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "watchops_chat_duration_seconds",
			Help:    "WatchOps-Lite chat request duration in seconds.",
			Buckets: prometheus.DefBuckets,
		}),
		toolCalls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_tool_calls_total",
			Help: "Total number of WatchOps-Lite tool calls.",
		}, []string{"tool", "status"}),
		toolDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "watchops_tool_duration_seconds",
			Help:    "WatchOps-Lite tool call duration in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"tool"}),
		toolErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_tool_errors_total",
			Help: "Total number of WatchOps-Lite tool errors.",
		}, []string{"tool", "error_code"}),
		ragSearchDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "watchops_rag_search_duration_seconds",
			Help:    "WatchOps-Lite knowledge retrieval duration in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"mode"}),
		sessionMemoryUnavailable: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "watchops_session_memory_unavailable_total",
			Help: "Total number of unavailable session memory operations.",
		}),
		agentFallback: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_agent_fallback_total",
			Help: "Total number of Agent fallbacks.",
		}, []string{"reason"}),
		summaryFallback: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_summary_fallback_total",
			Help: "Total number of session summary fallbacks.",
		}, []string{"reason"}),
		evalRuns: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_eval_runs_total",
			Help: "Total number of rule-based eval runs.",
		}, []string{"status"}),
		campusOutbox: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "watchops_campus_outbox_events",
			Help: "Current number of Campus outbox events by status.",
		}, []string{"status"}),
		campusStreamPending: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "watchops_campus_index_stream_pending",
			Help: "Current number of pending Campus index stream messages.",
		}),
		campusIndexTasks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_index_tasks_total",
			Help: "Total Campus index tasks by outcome.",
		}, []string{"status"}),
		campusIndexRetries: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "watchops_campus_index_retries_total",
			Help: "Total Campus index task retries.",
		}),
		campusESBulkDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "watchops_campus_es_bulk_duration_seconds",
			Help:    "Campus Elasticsearch bulk request duration in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"status"}),
		campusChunksIndexed: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "watchops_campus_chunks_indexed_total",
			Help: "Total Campus chunks successfully bulk indexed.",
		}),
		campusActivations: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_activation_total",
			Help: "Total Campus version activation attempts by outcome.",
		}, []string{"status"}),
		campusRetrievalCandidates: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_retrieval_candidates", Help: "Campus retrieval candidate counts by stage.",
			Buckets: []float64{0, 1, 2, 5, 10, 20, 50, 100},
		}, []string{"mode", "stage"}),
		campusRetrievalDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_retrieval_duration_seconds", Help: "Campus retrieval latency by stage.",
			Buckets: prometheus.DefBuckets,
		}, []string{"mode", "stage"}),
		campusRetrievalOutcomes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_retrieval_outcomes_total", Help: "Campus retrieval outcomes by mode.",
		}, []string{"mode", "outcome"}),
		campusEvidenceCandidates: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_evidence_candidates", Help: "Campus evidence counts by governance stage.",
			Buckets: []float64{0, 1, 2, 5, 10, 20, 50, 100},
		}, []string{"stage"}),
		campusEvidenceCoverage: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_evidence_coverage_total", Help: "Campus evidence coverage outcomes.",
		}, []string{"status"}),
		campusEvidenceDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "watchops_campus_evidence_duration_seconds", Help: "Campus evidence governance duration in seconds.",
			Buckets: prometheus.DefBuckets,
		}),
		campusSessionLoads: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_session_load_duration_seconds", Help: "Campus session focus load latency by outcome.",
			Buckets: prometheus.DefBuckets,
		}, []string{"outcome"}),
		campusSessionConflicts: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "watchops_campus_session_conflicts_total", Help: "Campus session focus optimistic concurrency conflicts.",
		}),
		campusMemoryQueries: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_memory_query_duration_seconds", Help: "Campus memory query latency by outcome.",
			Buckets: prometheus.DefBuckets,
		}, []string{"outcome"}),
		campusMemoryCandidates: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_memory_candidates", Help: "Campus memory candidate and filtered counts.",
			Buckets: []float64{0, 1, 2, 5, 10, 20, 50},
		}, []string{"stage"}),
		campusContextSize: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_context_characters", Help: "Campus context character counts.",
			Buckets: []float64{0, 256, 512, 1024, 2048, 4096, 8192, 16384},
		}, []string{"stage"}),
		campusContextTrimmed: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_context_trimmed_total", Help: "Campus context items trimmed by bounded section type.",
		}, []string{"type"}),
		campusContextDegraded: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "watchops_campus_context_degraded_total", Help: "Campus context builds degraded by optional memory failures.",
		}),
		campusDepartmentRuns: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_department_runs_total", Help: "Campus department runs by outcome.",
		}, []string{"status"}),
		campusDepartmentDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_department_duration_seconds", Help: "Campus department run latency.",
			Buckets: prometheus.DefBuckets,
		}, []string{"status"}),
		campusDepartmentSteps: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "watchops_campus_department_steps", Help: "Eino ReAct model steps per Campus department run.",
			Buckets: []float64{0, 1, 2, 3, 5, 8, 13},
		}),
		campusDepartmentTools: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_department_tool_calls", Help: "Campus department tool call counts.",
			Buckets: []float64{0, 1, 2, 3, 5, 8, 13},
		}, []string{"status"}),
		campusDepartmentCoverage: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_department_coverage_total", Help: "Campus department coverage before and after ReAct.",
		}, []string{"stage", "status"}),
		campusDepartmentStops: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_department_stops_total", Help: "Campus department stop reasons.",
		}, []string{"reason"}),
		campusDepartmentFanout: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_department_fanout_total", Help: "Campus department fan-out outcomes.",
		}, []string{"status"}),
		campusDepartmentFanoutDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "watchops_campus_department_fanout_duration_seconds", Help: "Campus department fan-out latency.",
			Buckets: prometheus.DefBuckets,
		}),
		campusDepartmentPartial: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "watchops_campus_department_partial_results", Help: "Partial department results per fan-out.",
			Buckets: []float64{0, 1, 2, 3, 5, 7},
		}),
		campusGlobalNodes: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_global_node_duration_seconds", Help: "Campus global graph node latency by bounded node and outcome.",
			Buckets: prometheus.DefBuckets,
		}, []string{"node", "outcome"}),
		campusGlobalRuns: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_global_runs_total", Help: "Campus global graph runs by final outcome.",
		}, []string{"outcome"}),
		campusGlobalDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_global_duration_seconds", Help: "Campus global graph runtime latency by final outcome.",
			Buckets: prometheus.DefBuckets,
		}, []string{"outcome"}),
		campusGlobalVerification: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_global_verification_total", Help: "Campus global verification decisions by bounded outcome.",
		}, []string{"outcome"}),
		campusGlobalRetries: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "watchops_campus_global_retries", Help: "Bounded synthesis retries per verification decision.",
			Buckets: []float64{0, 1, 2},
		}),
		campusBusinessTraceWrites: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_business_trace_writes_total", Help: "Campus business trace writes by stage and outcome.",
		}, []string{"stage", "status"}),
		campusFeedback: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_feedback_total", Help: "Campus feedback by bounded type and reason.",
		}, []string{"type", "reason"}),
		campusAttribution: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_feedback_attribution_total", Help: "Campus feedback attribution by gap type.",
		}, []string{"gap"}),
		campusReplayCases: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_replay_cases_total", Help: "Campus replay case outcomes.",
		}, []string{"outcome"}),
		campusRegressionCases: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_regression_cases_total", Help: "Campus regression comparison outcomes.",
		}, []string{"outcome"}),
		campusRegressionDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "watchops_campus_regression_duration_seconds", Help: "Campus regression suite duration by outcome.",
			Buckets: prometheus.DefBuckets,
		}, []string{"outcome"}),
		campusCandidateRegressions: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "watchops_campus_candidate_regressions_total", Help: "Candidate validation runs that detected regressions.",
		}),
		campusRetentionRuns: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watchops_campus_retention_runs_total", Help: "Campus trace retention runs by bounded mode and outcome.",
		}, []string{"mode", "outcome"}),
	}
	registry.MustRegister(
		collector.httpRequests,
		collector.httpDuration,
		collector.httpInFlight,
		collector.llmRequests,
		collector.llmDuration,
		collector.llmTokens,
		collector.readinessChecks,
		collector.chatRequests,
		collector.chatDuration,
		collector.toolCalls,
		collector.toolDuration,
		collector.toolErrors,
		collector.ragSearchDuration,
		collector.sessionMemoryUnavailable,
		collector.agentFallback,
		collector.summaryFallback,
		collector.evalRuns,
		collector.campusOutbox,
		collector.campusStreamPending,
		collector.campusIndexTasks,
		collector.campusIndexRetries,
		collector.campusESBulkDuration,
		collector.campusChunksIndexed,
		collector.campusActivations,
		collector.campusRetrievalCandidates,
		collector.campusRetrievalDuration,
		collector.campusRetrievalOutcomes,
		collector.campusEvidenceCandidates,
		collector.campusEvidenceCoverage,
		collector.campusEvidenceDuration,
		collector.campusSessionLoads,
		collector.campusSessionConflicts,
		collector.campusMemoryQueries,
		collector.campusMemoryCandidates,
		collector.campusContextSize,
		collector.campusContextTrimmed,
		collector.campusContextDegraded,
		collector.campusDepartmentRuns,
		collector.campusDepartmentDuration,
		collector.campusDepartmentSteps,
		collector.campusDepartmentTools,
		collector.campusDepartmentCoverage,
		collector.campusDepartmentStops,
		collector.campusDepartmentFanout,
		collector.campusDepartmentFanoutDuration,
		collector.campusDepartmentPartial,
		collector.campusGlobalNodes,
		collector.campusGlobalRuns,
		collector.campusGlobalDuration,
		collector.campusGlobalVerification,
		collector.campusGlobalRetries,
		collector.campusBusinessTraceWrites,
		collector.campusFeedback,
		collector.campusAttribution,
		collector.campusReplayCases,
		collector.campusRegressionCases,
		collector.campusRegressionDuration,
		collector.campusCandidateRegressions,
		collector.campusRetentionRuns,
	)
	return collector
}

func (c *Collector) Handler() http.Handler {
	return promhttp.HandlerFor(c.registry, promhttp.HandlerOpts{})
}

func SetDefault(collector *Collector) {
	defaultMu.Lock()
	defaultCollector = collector
	defaultMu.Unlock()
}

func current() *Collector {
	defaultMu.RLock()
	collector := defaultCollector
	defaultMu.RUnlock()
	return collector
}

func ObserveHTTPRequest(method, route, status string, duration time.Duration) {
	if collector := current(); collector != nil {
		collector.httpRequests.WithLabelValues(method, route, status).Inc()
		collector.httpDuration.WithLabelValues(method, route).Observe(duration.Seconds())
	}
}

func AddHTTPInFlight(delta float64) {
	if collector := current(); collector != nil {
		collector.httpInFlight.Add(delta)
	}
}

func ObserveLLM(provider, model, status string, duration time.Duration, promptTokens, completionTokens int) {
	if collector := current(); collector != nil {
		collector.llmRequests.WithLabelValues(provider, model, status).Inc()
		collector.llmDuration.WithLabelValues(provider, model, status).Observe(duration.Seconds())
		collector.llmTokens.WithLabelValues(provider, model, "prompt").Add(float64(promptTokens))
		collector.llmTokens.WithLabelValues(provider, model, "completion").Add(float64(completionTokens))
	}
}

func SetReadinessCheck(name string, ready bool) {
	if collector := current(); collector != nil {
		value := 0.0
		if ready {
			value = 1
		}
		collector.readinessChecks.WithLabelValues(name).Set(value)
	}
}

func ObserveChat(success bool, duration time.Duration) {
	if collector := current(); collector != nil {
		status := "success"
		if !success {
			status = "error"
		}
		collector.chatRequests.WithLabelValues(status).Inc()
		collector.chatDuration.Observe(duration.Seconds())
	}
}

func ObserveTool(tool, errorCode string, duration time.Duration) {
	if collector := current(); collector != nil {
		status := "success"
		if errorCode != "" {
			status = "error"
			collector.toolErrors.WithLabelValues(tool, errorCode).Inc()
		}
		collector.toolCalls.WithLabelValues(tool, status).Inc()
		collector.toolDuration.WithLabelValues(tool).Observe(duration.Seconds())
	}
}

func ObserveRAGSearch(mode string, duration time.Duration) {
	if collector := current(); collector != nil {
		collector.ragSearchDuration.WithLabelValues(mode).Observe(duration.Seconds())
	}
}

func IncSessionMemoryUnavailable() {
	if collector := current(); collector != nil {
		collector.sessionMemoryUnavailable.Inc()
	}
}

func IncAgentFallback(reason string) {
	if collector := current(); collector != nil {
		collector.agentFallback.WithLabelValues(reason).Inc()
	}
}

func IncSummaryFallback(reason string) {
	if collector := current(); collector != nil {
		collector.summaryFallback.WithLabelValues(reason).Inc()
	}
}

func IncEvalRun(status string) {
	if collector := current(); collector != nil {
		collector.evalRuns.WithLabelValues(status).Inc()
	}
}

func SetCampusOutbox(status string, count int64) {
	if collector := current(); collector != nil {
		collector.campusOutbox.WithLabelValues(status).Set(float64(count))
	}
}

func SetCampusStreamPending(count int64) {
	if collector := current(); collector != nil {
		collector.campusStreamPending.Set(float64(count))
	}
}

func ObserveCampusIndexTask(status string) {
	if collector := current(); collector != nil {
		collector.campusIndexTasks.WithLabelValues(status).Inc()
	}
}

func IncCampusIndexRetry() {
	if collector := current(); collector != nil {
		collector.campusIndexRetries.Inc()
	}
}

func ObserveCampusESBulk(success bool, chunks int, duration time.Duration) {
	if collector := current(); collector != nil {
		status := "success"
		if !success {
			status = "error"
		}
		collector.campusESBulkDuration.WithLabelValues(status).Observe(duration.Seconds())
		if success {
			collector.campusChunksIndexed.Add(float64(chunks))
		}
	}
}

func ObserveCampusActivation(success bool) {
	if collector := current(); collector != nil {
		status := "success"
		if !success {
			status = "error"
		}
		collector.campusActivations.WithLabelValues(status).Inc()
	}
}

func ObserveCampusRetrieval(mode string, bm25, dense, fusion, reranked, preValidation, postValidation int, factValidation, total time.Duration) {
	if collector := current(); collector != nil {
		for stage, count := range map[string]int{
			"bm25": bm25, "dense": dense, "fusion": fusion, "rerank": reranked,
			"pre_validation": preValidation, "post_validation": postValidation,
		} {
			collector.campusRetrievalCandidates.WithLabelValues(mode, stage).Observe(float64(count))
		}
		collector.campusRetrievalDuration.WithLabelValues(mode, "fact_validation").Observe(factValidation.Seconds())
		collector.campusRetrievalDuration.WithLabelValues(mode, "total").Observe(total.Seconds())
		outcome := "non_empty"
		if postValidation == 0 {
			outcome = "empty"
		}
		collector.campusRetrievalOutcomes.WithLabelValues(mode, outcome).Inc()
	}
}

func ObserveCampusEvidence(raw, valid, rejected, allowlist int, complete bool, missing int, duration time.Duration) {
	if collector := current(); collector != nil {
		for stage, count := range map[string]int{
			"raw": raw, "valid": valid, "rejected": rejected, "allowlist": allowlist, "missing": missing,
		} {
			collector.campusEvidenceCandidates.WithLabelValues(stage).Observe(float64(count))
		}
		status := "complete"
		if !complete {
			status = "partial"
		}
		collector.campusEvidenceCoverage.WithLabelValues(status).Inc()
		collector.campusEvidenceDuration.Observe(duration.Seconds())
	}
}

func ObserveCampusSessionLoad(outcome string, duration time.Duration) {
	if collector := current(); collector != nil {
		collector.campusSessionLoads.WithLabelValues(outcome).Observe(duration.Seconds())
	}
}

func ObserveCampusSessionConflict() {
	if collector := current(); collector != nil {
		collector.campusSessionConflicts.Inc()
	}
}

func ObserveCampusMemoryQuery(outcome string, candidates, filtered int, duration time.Duration) {
	if collector := current(); collector != nil {
		collector.campusMemoryQueries.WithLabelValues(outcome).Observe(duration.Seconds())
		collector.campusMemoryCandidates.WithLabelValues("candidate").Observe(float64(candidates))
		collector.campusMemoryCandidates.WithLabelValues("filtered").Observe(float64(filtered))
	}
}

func ObserveCampusContext(input, output int, trimmed map[string]int, degraded bool, _ time.Duration) {
	if collector := current(); collector != nil {
		collector.campusContextSize.WithLabelValues("input").Observe(float64(input))
		collector.campusContextSize.WithLabelValues("output").Observe(float64(output))
		for kind, count := range trimmed {
			collector.campusContextTrimmed.WithLabelValues(kind).Add(float64(count))
		}
		if degraded {
			collector.campusContextDegraded.Inc()
		}
	}
}

func ObserveCampusDepartment(status, stopReason string, steps, toolCalls, toolFailures int,
	coverageBefore, coverageAfter bool, duration time.Duration) {
	if collector := current(); collector != nil {
		collector.campusDepartmentRuns.WithLabelValues(status).Inc()
		collector.campusDepartmentDuration.WithLabelValues(status).Observe(duration.Seconds())
		collector.campusDepartmentSteps.Observe(float64(steps))
		collector.campusDepartmentTools.WithLabelValues("all").Observe(float64(toolCalls))
		collector.campusDepartmentTools.WithLabelValues("failed").Observe(float64(toolFailures))
		before := "incomplete"
		if coverageBefore {
			before = "complete"
		}
		after := "incomplete"
		if coverageAfter {
			after = "complete"
		}
		collector.campusDepartmentCoverage.WithLabelValues("before", before).Inc()
		collector.campusDepartmentCoverage.WithLabelValues("after", after).Inc()
		if stopReason != "" {
			collector.campusDepartmentStops.WithLabelValues(stopReason).Inc()
		}
	}
}

func ObserveCampusDepartmentFanout(status string, partialResults int, duration time.Duration) {
	if collector := current(); collector != nil {
		collector.campusDepartmentFanout.WithLabelValues(status).Inc()
		collector.campusDepartmentFanoutDuration.Observe(duration.Seconds())
		collector.campusDepartmentPartial.Observe(float64(partialResults))
	}
}

func ObserveCampusGlobalNode(node, outcome string, duration time.Duration) {
	if collector := current(); collector != nil {
		collector.campusGlobalNodes.WithLabelValues(node, outcome).Observe(duration.Seconds())
	}
}

func ObserveCampusGlobalRuntime(outcome string, duration time.Duration) {
	if collector := current(); collector != nil {
		collector.campusGlobalRuns.WithLabelValues(outcome).Inc()
		collector.campusGlobalDuration.WithLabelValues(outcome).Observe(duration.Seconds())
	}
}

func ObserveCampusGlobalVerification(outcome string, retries int) {
	if collector := current(); collector != nil {
		collector.campusGlobalVerification.WithLabelValues(outcome).Inc()
		collector.campusGlobalRetries.Observe(float64(retries))
	}
}

func ObserveCampusBusinessTraceWrite(stage string, success bool) {
	if collector := current(); collector != nil {
		status := "success"
		if !success {
			status = "failure"
		}
		collector.campusBusinessTraceWrites.WithLabelValues(stage, status).Inc()
	}
}

func ObserveCampusFeedback(kind, reason string) {
	if collector := current(); collector != nil {
		collector.campusFeedback.WithLabelValues(kind, reason).Inc()
	}
}

func ObserveCampusAttribution(gap string) {
	if collector := current(); collector != nil {
		collector.campusAttribution.WithLabelValues(gap).Inc()
	}
}

func ObserveCampusReplay(outcome string) {
	if collector := current(); collector != nil {
		collector.campusReplayCases.WithLabelValues(outcome).Inc()
	}
}

func ObserveCampusRegressionCase(outcome string) {
	if collector := current(); collector != nil {
		collector.campusRegressionCases.WithLabelValues(outcome).Inc()
		if outcome == "regression" {
			collector.campusCandidateRegressions.Inc()
		}
	}
}

func ObserveCampusRegressionRun(outcome string, duration time.Duration) {
	if collector := current(); collector != nil {
		collector.campusRegressionDuration.WithLabelValues(outcome).Observe(duration.Seconds())
	}
}

func ObserveCampusRetention(dryRun, success bool) {
	if collector := current(); collector != nil {
		mode, outcome := "delete", "success"
		if dryRun {
			mode = "dry_run"
		}
		if !success {
			outcome = "failure"
		}
		collector.campusRetentionRuns.WithLabelValues(mode, outcome).Inc()
	}
}
