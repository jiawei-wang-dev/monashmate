package campusgraph

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

type ExecutionMode string

const (
	ExecutionModeOnline ExecutionMode = "online"
	ExecutionModeReplay ExecutionMode = "replay"
)

type StrategyVersions struct {
	Intent          string `json:"intent"`
	Route           string `json:"route"`
	Retrieval       string `json:"retrieval"`
	Evidence        string `json:"evidence"`
	DepartmentSkill string `json:"department_skill"`
	Synthesis       string `json:"synthesis"`
	Verify          string `json:"verify"`
}

func DefaultStrategyVersions() StrategyVersions {
	return StrategyVersions{Intent: "campus-intent-v5", Route: "campus-route-v5",
		Retrieval: "campus-hybrid-v1", Evidence: "campus-evidence-v1",
		DepartmentSkill: "campus-department-v4", Synthesis: "campus-synthesis-v5", Verify: "campus-verify-v2"}
}

type PrincipalSnapshot struct {
	SubjectHash     string              `json:"subject_hash"`
	Role            string              `json:"role"`
	GlobalScope     bool                `json:"global_scope"`
	DepartmentScope []fact.DepartmentID `json:"department_scope"`
}

type BusinessTraceStart struct {
	TraceID          string            `json:"trace_id,omitempty"`
	RequestID        string            `json:"request_id"`
	ResponseID       string            `json:"response_id"`
	SessionID        string            `json:"session_id"`
	UserID           string            `json:"user_id"`
	Query            string            `json:"query"`
	StructuredInput  StructuredInput   `json:"structured_input"`
	Principal        PrincipalSnapshot `json:"principal"`
	AsOf             time.Time         `json:"as_of"`
	Mode             ExecutionMode     `json:"mode"`
	StartedAt        time.Time         `json:"started_at"`
	RetentionUntil   time.Time         `json:"retention_until"`
	StrategyVersions StrategyVersions  `json:"strategy_versions"`
}

type BusinessEventType string

const (
	EventTraceStarted        BusinessEventType = "trace.started"
	EventIntentCompleted     BusinessEventType = "intent.completed"
	EventRouteCompleted      BusinessEventType = "route.completed"
	EventMemoryCompleted     BusinessEventType = "memory.completed"
	EventDepartmentCompleted BusinessEventType = "department.completed"
	EventContextCompleted    BusinessEventType = "context.completed"
	EventSynthesisCompleted  BusinessEventType = "synthesis.completed"
	EventVerifyCompleted     BusinessEventType = "verify.completed"
	EventFinalizeCompleted   BusinessEventType = "finalize.completed"
	EventFeedbackCopy        BusinessEventType = "feedback.copy"
	EventFeedbackFollowUp    BusinessEventType = "feedback.follow_up"
	EventFeedbackAbandon     BusinessEventType = "feedback.abandon"
)

type BusinessTraceEvent struct {
	Type         BusinessEventType `json:"type"`
	Timestamp    time.Time         `json:"timestamp"`
	DepartmentID fact.DepartmentID `json:"department_id,omitempty"`
	Outcome      string            `json:"outcome"`
	Payload      any               `json:"payload,omitempty"`
}

type IntentEventPayload struct {
	Intent IntentResult `json:"intent"`
}

type RouteEventPayload struct {
	Route        *RouteResult                   `json:"route,omitempty"`
	Requirements []evidence.CoverageRequirement `json:"requirements"`
}

type MemoryEventPayload struct {
	CandidateIDs []string `json:"candidate_ids"`
	Degraded     bool     `json:"degraded"`
}

type DepartmentEventPayload struct {
	ModelCalls          int                       `json:"model_calls"`
	SummaryGenerated    bool                      `json:"summary_generated"`
	SummaryEvidenceIDs  []evidence.EvidenceID     `json:"summary_evidence_ids,omitempty"`
	TaskID              string                    `json:"task_id"`
	Requirements        []string                  `json:"requirements"`
	Status              department.Status         `json:"status"`
	StopReason          department.StopReason     `json:"stop_reason"`
	ToolRuns            []department.ToolRun      `json:"tool_runs"`
	Retrieval           department.RetrievalTrace `json:"retrieval"`
	EvidenceIDs         []evidence.EvidenceID     `json:"evidence_ids"`
	MissingRequirements []string                  `json:"missing_requirements"`
	Usage               department.BudgetUsage    `json:"usage"`
	Duration            time.Duration             `json:"duration"`
}

type EvidenceTraceItem struct {
	EvidenceID      evidence.EvidenceID    `json:"evidence_id"`
	Source          evidence.SourceType    `json:"source"`
	ChunkID         string                 `json:"chunk_id,omitempty"`
	VersionID       string                 `json:"version_id,omitempty"`
	DocumentID      string                 `json:"document_id,omitempty"`
	DepartmentID    fact.DepartmentID      `json:"department_id,omitempty"`
	Score           evidence.EvidenceScore `json:"score"`
	Citable         bool                   `json:"citable"`
	RequirementKeys []string               `json:"requirement_keys,omitempty"`
	Accepted        bool                   `json:"accepted"`
	RejectReason    evidence.RejectReason  `json:"reject_reason,omitempty"`
}

type ContextEventPayload struct {
	EvidenceIDs      []evidence.EvidenceID   `json:"evidence_ids"`
	MemoryIDs        []string                `json:"memory_ids"`
	Coverage         evidence.CoverageReport `json:"coverage"`
	InputCharacters  int                     `json:"input_characters"`
	OutputCharacters int                     `json:"output_characters"`
	Skills           []string                `json:"skills"`
}

type SynthesisEventPayload struct {
	ClaimIDs       []string              `json:"claim_ids"`
	EvidenceIDs    []evidence.EvidenceID `json:"evidence_ids"`
	Missing        []string              `json:"missing_requirements"`
	Confidence     float64               `json:"confidence"`
	ProviderFailed bool                  `json:"provider_failed"`
}

type FinalizeEventPayload struct {
	Answer         string                         `json:"answer,omitempty"`
	Outcome        FinalOutcome                   `json:"outcome"`
	DisplayMapping map[string]evidence.EvidenceID `json:"display_mapping"`
	EvidenceIDs    []evidence.EvidenceID          `json:"evidence_ids"`
}

type LatencySummary struct {
	TotalMS int64            `json:"total_ms"`
	NodesMS map[string]int64 `json:"nodes_ms"`
}

type BusinessTraceSnapshot struct {
	Intent           IntentResult             `json:"intent"`
	Route            *RouteResult             `json:"route,omitempty"`
	DepartmentRuns   []DepartmentEventPayload `json:"department_runs"`
	Evidence         []EvidenceTraceItem      `json:"evidence"`
	Coverage         evidence.CoverageReport  `json:"coverage"`
	Context          ContextEventPayload      `json:"context"`
	Synthesis        AnswerDraft              `json:"synthesis"`
	Verification     VerificationResult       `json:"verification"`
	Finalize         FinalizeEventPayload     `json:"finalize"`
	Degraded         DegradedFlags            `json:"degraded"`
	Latency          LatencySummary           `json:"latency"`
	StrategyVersions StrategyVersions         `json:"strategy_versions"`
}

type BusinessTraceCompletion struct {
	CompletedAt time.Time             `json:"completed_at"`
	Outcome     FinalOutcome          `json:"outcome"`
	Status      string                `json:"status"`
	ErrorCode   string                `json:"error_code,omitempty"`
	Snapshot    BusinessTraceSnapshot `json:"snapshot"`
}

type BusinessTraceRecorder interface {
	Start(context.Context, BusinessTraceStart) (string, error)
	Append(context.Context, string, BusinessTraceEvent) error
	Complete(context.Context, string, BusinessTraceCompletion) error
}

func buildBusinessSnapshot(state CampusGraphState, result CampusFinalResult, total time.Duration, versions StrategyVersions) BusinessTraceSnapshot {
	departmentRuns := make([]DepartmentEventPayload, 0, len(state.DepartmentResults))
	for _, item := range state.DepartmentResults {
		departmentRuns = append(departmentRuns, departmentPayload(item))
	}
	evidenceItems := make([]EvidenceTraceItem, 0, len(state.AggregatedEvidence.ValidEvidence)+len(state.RejectedEvidence))
	for _, item := range state.AggregatedEvidence.ValidEvidence {
		evidenceItems = append(evidenceItems, EvidenceTraceItem{EvidenceID: item.ID, Source: item.SourceType,
			ChunkID: item.ChunkID, VersionID: item.VersionID, DocumentID: item.DocumentID,
			DepartmentID: item.DepartmentID, Score: item.Score, Citable: item.Citable,
			RequirementKeys: append([]string(nil), item.RequirementKeys...), Accepted: true})
	}
	for _, item := range state.RejectedEvidence {
		evidenceItems = append(evidenceItems, EvidenceTraceItem{EvidenceID: item.Evidence.ID, Source: item.Evidence.SourceType,
			ChunkID: item.Evidence.ChunkID, VersionID: item.Evidence.VersionID, DocumentID: item.Evidence.DocumentID,
			DepartmentID: item.Evidence.DepartmentID, Citable: false,
			RequirementKeys: append([]string(nil), item.Evidence.RequirementKeys...), RejectReason: item.Reason})
	}
	display := make(map[string]evidence.EvidenceID, len(result.Citations))
	finalEvidence := make([]evidence.EvidenceID, 0, len(result.Citations))
	for _, citation := range result.Citations {
		display[citation.DisplayID] = citation.EvidenceID
		finalEvidence = append(finalEvidence, citation.EvidenceID)
	}
	latencies := map[string]int64{}
	for _, event := range state.TraceMetadata.Events {
		latencies[event.Node] += event.Duration.Milliseconds()
	}
	contextSummary := ContextEventPayload{EvidenceIDs: append([]evidence.EvidenceID(nil), state.ContextBundle.Trace.EvidenceIDs...),
		MemoryIDs: append([]string(nil), state.ContextBundle.Trace.MemoryIDsUsed...), Coverage: state.Coverage,
		InputCharacters: state.ContextBundle.Trace.InputCharacters, OutputCharacters: state.ContextBundle.Trace.OutputCharacters,
		Skills: append([]string(nil), state.ResolvedSkills...)}
	return BusinessTraceSnapshot{Intent: state.Intent, Route: state.Route, DepartmentRuns: departmentRuns,
		Evidence: evidenceItems, Coverage: state.Coverage, Context: contextSummary, Synthesis: state.AnswerDraft,
		Verification: state.Verification, Finalize: FinalizeEventPayload{Outcome: result.Outcome, Answer: result.Answer,
			DisplayMapping: display, EvidenceIDs: finalEvidence}, Degraded: state.DegradedFlags,
		Latency: LatencySummary{TotalMS: total.Milliseconds(), NodesMS: latencies}, StrategyVersions: versions}
}

func departmentPayload(item department.DepartmentResult) DepartmentEventPayload {
	return DepartmentEventPayload{ModelCalls: item.Trace.ModelCalls, SummaryGenerated: item.SummaryGenerated, SummaryEvidenceIDs: append([]evidence.EvidenceID(nil), item.SummaryEvidenceIDs...), TaskID: item.TaskID, Status: item.Status, StopReason: item.StopReason,
		ToolRuns: append([]department.ToolRun(nil), item.ToolRuns...), Retrieval: item.Trace.Retrieval,
		EvidenceIDs:         append([]evidence.EvidenceID(nil), item.Trace.EvidenceIDs...),
		MissingRequirements: append([]string(nil), item.Missing...), Usage: item.Usage, Duration: item.Latency}
}

func (r *Runtime) appendBusinessEvent(ctx context.Context, traceID string, event BusinessTraceEvent) error {
	if r.config.BusinessTrace == nil || strings.TrimSpace(traceID) == "" {
		return nil
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = r.now()
	}
	return r.config.BusinessTrace.Append(ctx, traceID, event)
}

func (r *Runtime) recordBusinessEvent(ctx context.Context, state *CampusGraphState, event BusinessTraceEvent) {
	if state == nil || state.BusinessTraceID == "" || r.config.BusinessTrace == nil {
		return
	}
	err := r.appendBusinessEvent(ctx, state.BusinessTraceID, event)
	metrics.ObserveCampusBusinessTraceWrite("event", err == nil)
	if err != nil {
		state.DegradedFlags.TraceUnavailable = true
		state.DegradedFlags.Reasons = appendUnique(state.DegradedFlags.Reasons, "business_trace_event_failed")
		state.TraceMetadata.Degraded = state.DegradedFlags
	}
}

func traceCompletionStatus(outcome FinalOutcome, err error) string {
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "aborted"
		}
		return "failed"
	}
	if outcome == OutcomeHITL {
		return "hitl"
	}
	if outcome == OutcomeFailed {
		return "failed"
	}
	return "completed"
}

func normalizeExecutionMode(mode ExecutionMode) ExecutionMode {
	if mode == "" {
		return ExecutionModeOnline
	}
	return mode
}

func sortedDepartmentScope(values []fact.DepartmentID) []fact.DepartmentID {
	result := append([]fact.DepartmentID(nil), values...)
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func traceErrorCode(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "TIMEOUT"
	}
	if errors.Is(err, context.Canceled) {
		return "CANCELLED"
	}
	return fmt.Sprintf("%T", err)
}
