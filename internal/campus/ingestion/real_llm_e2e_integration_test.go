package ingestion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	campuscontext "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/context"
	campusdepartment "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	campusgraph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	provider "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/provider"
	campusretrieval "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	campusevaluation "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval/evaluation"
	llmprovider "github.com/jiawei-wang-dev/WatchOps-Lite/internal/llm"
)

const (
	realLLMModel          = "Qwen/Qwen3.8-27B"
	realLLMInputPrice     = 1.8
	realLLMOutputPrice    = 14.4
	realLLMBudgetCNY      = 1.0
	realLLMRequestTimeout = 60 * time.Second
	realLLMGraphTimeout   = 2 * time.Minute
)

type realLLMEvaluation struct {
	Model              string              `json:"model"`
	Cases              []realLLMCaseResult `json:"cases"`
	Requests           int64               `json:"requests"`
	InputTokens        int64               `json:"input_tokens"`
	OutputTokens       int64               `json:"output_tokens"`
	TotalTokens        int64               `json:"total_tokens"`
	EstimatedCostCNY   float64             `json:"estimated_cost_cny"`
	ScopeLeakage       int                 `json:"scope_leakage"`
	InvalidCitations   int                 `json:"invalid_citations"`
	ToolCalls          int                 `json:"tool_calls"`
	ToolCallSuccessful bool                `json:"tool_call_successful"`
}

type realLLMCaseResult struct {
	ID                  string                         `json:"id"`
	Query               string                         `json:"query"`
	Intent              campusgraph.IntentType         `json:"intent"`
	Department          fact.DepartmentID              `json:"department"`
	Outcome             campusgraph.FinalOutcome       `json:"outcome"`
	AcceptedDepartments []fact.DepartmentID            `json:"accepted_departments"`
	RejectedDepartments []campusgraph.RouteRejection   `json:"rejected_departments"`
	Requirements        []evidence.CoverageRequirement `json:"requirements"`
	Coverage            evidence.CoverageReport        `json:"coverage"`
	EvidenceIDs         []evidence.EvidenceID          `json:"evidence_ids"`
	CitationDetails     []campusgraph.Citation         `json:"citation_details"`
	Verification        campusgraph.VerificationResult `json:"verification"`
	ToolCalls           int                            `json:"tool_calls"`
	Evidence            int                            `json:"evidence"`
	Citations           int                            `json:"citations"`
	CitationValid       bool                           `json:"citation_valid"`
	ScopeLeakage        bool                           `json:"scope_leakage"`
	ExpectedTermHits    int                            `json:"expected_term_hits"`
	ExpectedTerms       int                            `json:"expected_terms"`
	LatencyMS           int64                          `json:"latency_ms"`
	InputTokens         int64                          `json:"input_tokens"`
	OutputTokens        int64                          `json:"output_tokens"`
	NodeUsage           map[string]realLLMNodeUsage    `json:"node_usage"`
	NodeExecutions      []realLLMNodeExecution         `json:"node_executions"`
	ErrorCode           string                         `json:"error_code,omitempty"`
	Answer              string                         `json:"answer"`
}

type realLLMNodeUsage struct {
	Requests     int64 `json:"requests"`
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
	TotalTokens  int64 `json:"total_tokens"`
	Failures     int64 `json:"failures"`
	LatencyMS    int64 `json:"latency_ms"`
}

type realLLMNodeExecution struct {
	Node      string `json:"node"`
	Outcome   string `json:"outcome"`
	LatencyMS int64  `json:"latency_ms"`
}

func runRealLLMGlobalGraphEvaluation(
	t *testing.T,
	ctx context.Context,
	factService *fact.Service,
	retrievalService *campusretrieval.Service,
	departmentRunner *campusdepartment.Runner,
	cases []campusevaluation.Case,
	documentIDsByFilename map[string]string,
	suffix string,
) {
	t.Helper()
	selectedCaseID := strings.TrimSpace(os.Getenv("WATCHOPS_LLM_REAL_E2E_CASE_ID"))
	recoveryRun := selectedCaseID != ""
	maxCases := realLLMMaxCases(t)
	apiKey := strings.TrimSpace(os.Getenv("WATCHOPS_LLM_REAL_E2E_API_KEY"))
	if apiKey == "" {
		t.Fatal("WATCHOPS_LLM_REAL_E2E_API_KEY is required when real LLM E2E is enabled")
	}
	chatModel, err := llmprovider.NewOpenAICompatible(ctx, llmprovider.Config{
		Provider: "openai_compatible", BaseURL: "https://api.siliconflow.cn/v1", APIKey: apiKey,
		Model: realLLMModel, Temperature: 0.1, MaxTokens: 1024, Timeout: realLLMRequestTimeout,
		DisableThinking: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	models, err := provider.NewGlobalModels(chatModel)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := campusdepartment.NewConfigRegistry([]campusdepartment.DepartmentConfig{
		{DepartmentID: fact.DepartmentZFXY, Name: "中法学院", AllowedScope: []fact.DepartmentID{fact.DepartmentZFXY}, RetrievalMode: campusretrieval.ModeBM25},
		{DepartmentID: fact.DepartmentHQAQ, Name: "后勤与安全保卫部", AllowedScope: []fact.DepartmentID{fact.DepartmentHQAQ}, RetrievalMode: campusretrieval.ModeBM25},
	})
	if err != nil {
		t.Fatal(err)
	}
	fanout, err := campusdepartment.NewFanout(departmentRunner, campusdepartment.FanoutConfig{
		MaxConcurrentDepartments: 1, GlobalTimeout: 20 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	assembler, err := campuscontext.NewAssembler(campuscontext.Config{MaxCharacters: 16000, SingleItemMaxRunes: 1600})
	if err != nil {
		t.Fatal(err)
	}
	retryBudget := campusgraph.GlobalRetryBudget{MaxSynthesisRetries: 1}
	if recoveryRun {
		retryBudget.MaxSynthesisRetries = 0
	}
	runtime, err := campusgraph.NewRuntime(ctx, models, models, models, nil, nil, nil, fanout, assembler, registry, nil,
		campusgraph.Config{Timeout: realLLMGraphTimeout, RetryBudget: retryBudget,
			VerificationPolicy: campusgraph.VerificationPolicy{HITLOnConflict: true, HITLOnHighRiskMissing: true, HITLOnSemanticUncertain: true},
			StrategyVersions:   campusgraph.DefaultStrategyVersions()})
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{UserID: "phase11b11-real-llm", Role: auth.RoleDepartmentAdmin,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY, fact.DepartmentHQAQ})}
	ordered := representativeCasesFirst(cases)
	if recoveryRun {
		ordered = filterRealLLMCases(ordered, selectedCaseID)
		if len(ordered) != 1 {
			t.Fatalf("WATCHOPS_LLM_REAL_E2E_CASE_ID %q matched %d cases", selectedCaseID, len(ordered))
		}
	} else if maxCases > 0 && maxCases < len(ordered) {
		ordered = ordered[:maxCases]
	}
	report := realLLMEvaluation{Model: realLLMModel, Cases: make([]realLLMCaseResult, 0, len(ordered))}

	for index, item := range ordered {
		if estimatedRealLLMCost(chatModel.Snapshot()) >= realLLMBudgetCNY {
			populateRealLLMUsage(&report, chatModel.Snapshot())
			writeRealLLMReport(t, report)
			t.Fatalf("real LLM budget exhausted before QA %s: cost_cny=%.6f cap=%.2f",
				item.ID, report.EstimatedCostCNY, realLLMBudgetCNY)
		}
		before := chatModel.Snapshot()
		beforeOperations := models.OperationStats()
		started := time.Now()
		result, runErr := runtime.Run(ctx, campusgraph.Request{
			RequestID: "phase11b11-" + item.ID + "-" + suffix,
			SessionID: "phase11b11-session-" + item.ID + "-" + suffix,
			Principal: principal, RawQuery: item.Query,
			StructuredInput: campusgraph.StructuredInput{RequestedDepartments: []fact.DepartmentID{item.DepartmentID}},
			AsOf:            time.Now().UTC(),
		})
		after := chatModel.Snapshot()
		afterOperations := models.OperationStats()
		caseResult := evaluateRealLLMCase(item, result, runErr, time.Since(started), before, after,
			beforeOperations, afterOperations, documentIDsByFilename)
		report.Cases = append(report.Cases, caseResult)
		if caseResult.ScopeLeakage {
			report.ScopeLeakage++
		}
		if caseResult.Citations > 0 && !caseResult.CitationValid {
			report.InvalidCitations++
		}
		if runErr != nil {
			populateRealLLMUsage(&report, chatModel.Snapshot())
			writeRealLLMReport(t, report)
			t.Fatalf("real LLM QA %s failed: %v", item.ID, runErr)
		}
		if requests := after.Calls - before.Calls; requests > 4 {
			populateRealLLMUsage(&report, chatModel.Snapshot())
			writeRealLLMReport(t, report)
			t.Fatalf("real LLM QA %s used %d requests, cap is 4", item.ID, requests)
		}
		if result.Outcome != campusgraph.OutcomeAnswered || !result.Verification.Passed ||
			caseResult.ScopeLeakage || !caseResult.CitationValid || caseResult.ExpectedTermHits != caseResult.ExpectedTerms {
			populateRealLLMUsage(&report, chatModel.Snapshot())
			writeRealLLMReport(t, report)
			t.Fatalf("real LLM QA %s did not pass controlled checks: %#v", item.ID, caseResult)
		}
		if index == 2 {
			t.Log("three representative real LLM QA passed; continuing with the remaining frozen QA")
		}
	}
	if recoveryRun || maxCases > 0 {
		populateRealLLMUsage(&report, chatModel.Snapshot())
		requestCap := int64(4 * len(ordered))
		if report.Requests > requestCap {
			writeRealLLMReport(t, report)
			t.Fatalf("real LLM staged run used %d requests, cap is %d", report.Requests, requestCap)
		}
		writeRealLLMReport(t, report)
		t.Logf("real Agent staged run passed: cases=%d requests=%d input_tokens=%d output_tokens=%d cost_cny=%.6f",
			len(report.Cases), report.Requests, report.InputTokens, report.OutputTokens, report.EstimatedCostCNY)
		return
	}

	tool := &integrationDepartmentTool{}
	toolRunner := newIntegrationDepartmentRunner(t, retrievalService, factService, []campusdepartment.Tool{tool}, chatModel)
	toolBefore := chatModel.Snapshot()
	toolResult, toolErr := toolRunner.Run(ctx, integrationDepartmentTask(
		"tool-only", "请通过部门目录工具核对受控目录信息。", fact.DepartmentZFXY, time.Now().UTC(), true))
	toolAfter := chatModel.Snapshot()
	report.ToolCalls = len(toolResult.ToolRuns)
	report.ToolCallSuccessful = toolErr == nil && toolResult.Status == campusdepartment.StatusSuccess &&
		len(toolResult.ToolRuns) == 1 && toolResult.RequirementCoverage.Complete
	if toolAfter.Calls-toolBefore.Calls > 4 || !report.ToolCallSuccessful {
		writeRealLLMReport(t, report)
		t.Fatalf("real LLM tool calling failed: result=%#v error=%v requests=%d", toolResult, toolErr, toolAfter.Calls-toolBefore.Calls)
	}

	populateRealLLMUsage(&report, chatModel.Snapshot())
	if report.Requests > 40 {
		writeRealLLMReport(t, report)
		t.Fatalf("real Agent E2E used %d requests, cap excluding smoke is 40", report.Requests)
	}
	writeRealLLMReport(t, report)
	t.Logf("real Agent E2E passed: cases=%d requests=%d input_tokens=%d output_tokens=%d cost_cny=%.6f tool_calls=%d",
		len(report.Cases), report.Requests, report.InputTokens, report.OutputTokens, report.EstimatedCostCNY, report.ToolCalls)
}

func realLLMMaxCases(t *testing.T) int {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("WATCHOPS_LLM_REAL_E2E_MAX_CASES"))
	if raw == "" {
		return 0
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		t.Fatalf("WATCHOPS_LLM_REAL_E2E_MAX_CASES must be a positive integer, got %q", raw)
	}
	return value
}

func filterRealLLMCases(cases []campusevaluation.Case, selectedID string) []campusevaluation.Case {
	result := make([]campusevaluation.Case, 0, 1)
	for _, item := range cases {
		if item.ID == selectedID {
			result = append(result, item)
		}
	}
	return result
}

func representativeCasesFirst(cases []campusevaluation.Case) []campusevaluation.Case {
	priority := []string{"zf-open-proposal-word-count", "hq-emergency-phone", "hq-typhoon-outdoor"}
	result := make([]campusevaluation.Case, 0, len(cases))
	seen := make(map[string]struct{}, len(cases))
	for _, id := range priority {
		for _, item := range cases {
			if item.ID == id {
				result = append(result, item)
				seen[id] = struct{}{}
				break
			}
		}
	}
	for _, item := range cases {
		if _, ok := seen[item.ID]; !ok {
			result = append(result, item)
		}
	}
	return result
}

func evaluateRealLLMCase(item campusevaluation.Case, result campusgraph.CampusFinalResult, runErr error,
	latency time.Duration, before, after llmprovider.Snapshot,
	beforeOperations, afterOperations map[string]llmprovider.Snapshot,
	documentIDsByFilename map[string]string) realLLMCaseResult {
	value := realLLMCaseResult{ID: item.ID, Query: item.Query, Intent: result.IntentType,
		Department: item.DepartmentID, Outcome: result.Outcome, ToolCalls: result.Trace.ToolCalls,
		Requirements: append([]evidence.CoverageRequirement(nil), result.Trace.Requirements...),
		Coverage:     result.Trace.Coverage, EvidenceIDs: append([]evidence.EvidenceID(nil), result.Trace.EvidenceIDs...),
		CitationDetails: append([]campusgraph.Citation(nil), result.Citations...), Verification: result.Verification,
		Evidence: result.RetrievedCount, Citations: len(result.Citations), ExpectedTerms: len(item.ExpectedTerms),
		LatencyMS: latency.Milliseconds(), InputTokens: after.PromptTokens - before.PromptTokens,
		OutputTokens: after.CompletionTokens - before.CompletionTokens,
		NodeUsage:    operationUsageDelta(beforeOperations, afterOperations), Answer: result.Answer}
	for _, event := range result.Trace.Events {
		value.NodeExecutions = append(value.NodeExecutions, realLLMNodeExecution{
			Node: event.Node, Outcome: event.Outcome, LatencyMS: event.Duration.Milliseconds(),
		})
	}
	if runErr != nil {
		value.ErrorCode = realLLMErrorCode(runErr)
	}
	if result.Route != nil {
		value.AcceptedDepartments = append([]fact.DepartmentID(nil), result.Route.DepartmentIDs...)
		value.RejectedDepartments = append([]campusgraph.RouteRejection(nil), result.Route.Rejected...)
	}
	for _, term := range item.ExpectedTerms {
		if strings.Contains(strings.ReplaceAll(result.Answer, " ", ""), strings.ReplaceAll(term, " ", "")) {
			value.ExpectedTermHits++
		}
	}
	value.CitationValid = len(result.Citations) > 0
	relevantDocumentIDs := make(map[string]struct{}, len(item.RelevantFiles))
	for _, filename := range item.RelevantFiles {
		if documentID := strings.TrimSpace(documentIDsByFilename[filename]); documentID != "" {
			relevantDocumentIDs[documentID] = struct{}{}
		}
	}
	allowedEvidenceIDs := make(map[evidence.EvidenceID]struct{}, len(result.Trace.EvidenceIDs))
	for _, evidenceID := range result.Trace.EvidenceIDs {
		allowedEvidenceIDs[evidenceID] = struct{}{}
	}
	relevantDocumentCited := false
	for _, citation := range result.Citations {
		if citation.DepartmentID != item.DepartmentID {
			value.ScopeLeakage = true
		}
		if _, relevantDocument := relevantDocumentIDs[citation.DocumentID]; relevantDocument {
			relevantDocumentCited = true
		}
		_, allowedEvidence := allowedEvidenceIDs[citation.EvidenceID]
		if citation.EvidenceID == "" || citation.DocumentID == "" || citation.DocumentTitle == "" ||
			strings.TrimSpace(citation.Snippet) == "" || !allowedEvidence {
			value.CitationValid = false
		}
	}
	value.CitationValid = value.CitationValid && relevantDocumentCited
	for _, departmentID := range result.DepartmentIDs {
		if departmentID != item.DepartmentID {
			value.ScopeLeakage = true
		}
	}
	return value
}

func operationUsageDelta(before, after map[string]llmprovider.Snapshot) map[string]realLLMNodeUsage {
	result := make(map[string]realLLMNodeUsage, len(after))
	for operation, current := range after {
		previous := before[operation]
		delta := realLLMNodeUsage{
			Requests: current.Calls - previous.Calls, InputTokens: current.PromptTokens - previous.PromptTokens,
			OutputTokens: current.CompletionTokens - previous.CompletionTokens,
			TotalTokens:  current.TotalTokens - previous.TotalTokens, Failures: current.Failed - previous.Failed,
			LatencyMS: (current.TotalLatency - previous.TotalLatency).Milliseconds(),
		}
		if delta.Requests > 0 {
			result[operation] = delta
		}
	}
	return result
}

func realLLMErrorCode(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	default:
		return "graph_execution_failed"
	}
}

func estimatedRealLLMCost(stats llmprovider.Snapshot) float64 {
	return float64(stats.PromptTokens)*realLLMInputPrice/1_000_000 +
		float64(stats.CompletionTokens)*realLLMOutputPrice/1_000_000
}

func populateRealLLMUsage(report *realLLMEvaluation, stats llmprovider.Snapshot) {
	report.Requests = stats.Calls
	report.InputTokens = stats.PromptTokens
	report.OutputTokens = stats.CompletionTokens
	report.TotalTokens = stats.TotalTokens
	report.EstimatedCostCNY = estimatedRealLLMCost(stats)
}

func writeRealLLMReport(t *testing.T, report realLLMEvaluation) {
	t.Helper()
	path := strings.TrimSpace(os.Getenv("WATCHOPS_LLM_REAL_E2E_REPORT"))
	if path == "" {
		path = "/tmp/watchops-phase11b11-real-e2e.json"
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("encode real LLM report: %v", err)
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o600); err != nil {
		t.Fatalf("write real LLM report: %v", err)
	}
	t.Logf("real LLM evaluation report written to %s", fmt.Sprintf("%q", path))
}

func TestEvaluateRealLLMCaseCitationBoundary(t *testing.T) {
	item := campusevaluation.Case{
		ID: "case", DepartmentID: fact.DepartmentHQAQ, ExpectedTerms: []string{"禁止涉水"},
		RelevantFiles: []string{"expected.pdf"},
	}
	result := campusgraph.CampusFinalResult{
		Answer: "禁止涉水", Outcome: campusgraph.OutcomeAnswered,
		Trace: campusgraph.GlobalTraceData{EvidenceIDs: []evidence.EvidenceID{"EV-expected", "EV-supporting"}},
		Citations: []campusgraph.Citation{
			{EvidenceID: "EV-expected", DocumentID: "doc-expected", DocumentTitle: "防台提示", DepartmentID: fact.DepartmentHQAQ, Snippet: "禁止涉水"},
			{EvidenceID: "EV-supporting", DocumentID: "doc-supporting", DocumentTitle: "暴雨提醒", DepartmentID: fact.DepartmentHQAQ, Snippet: "避开积水"},
		},
	}
	documentIDs := map[string]string{"expected.pdf": "doc-expected"}

	got := evaluateRealLLMCase(item, result, nil, time.Second, llmprovider.Snapshot{}, llmprovider.Snapshot{}, nil, nil, documentIDs)
	if !got.CitationValid {
		t.Fatal("expected authoritative citation plus supporting in-scope evidence to be valid")
	}

	result.Citations[1].EvidenceID = "EV-not-retrieved"
	got = evaluateRealLLMCase(item, result, nil, time.Second, llmprovider.Snapshot{}, llmprovider.Snapshot{}, nil, nil, documentIDs)
	if got.CitationValid {
		t.Fatal("citation outside the retrieved evidence allowlist must be rejected")
	}

	result.Citations = result.Citations[1:]
	result.Citations[0].EvidenceID = "EV-supporting"
	got = evaluateRealLLMCase(item, result, nil, time.Second, llmprovider.Snapshot{}, llmprovider.Snapshot{}, nil, nil, documentIDs)
	if got.CitationValid {
		t.Fatal("at least one frozen relevant document must be cited")
	}
}
