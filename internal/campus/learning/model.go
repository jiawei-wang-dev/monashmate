package learning

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

var (
	ErrInvalidArgument             = errors.New("invalid campus learning argument")
	ErrNotFound                    = errors.New("campus learning record not found")
	ErrUnavailable                 = errors.New("campus learning store unavailable")
	ErrForbidden                   = errors.New("campus learning access forbidden")
	ErrEvidenceNotInTrace          = errors.New("feedback evidence is not part of the trace")
	ErrClaimNotInTrace             = errors.New("feedback claim is not part of the trace")
	ErrHistoricalReplayUnavailable = errors.New("historical replay fact path is unavailable")
	ErrHITLConflict                = errors.New("campus HITL state conflict")
)

type HITLStatus string

const (
	HITLPendingReview HITLStatus = "pending_review"
	HITLApproved      HITLStatus = "approved"
	HITLRejected      HITLStatus = "rejected"
	HITLResolved      HITLStatus = "resolved"
)

type HITLCase struct {
	ID                  string                `json:"case_id"`
	TraceID             string                `json:"trace_id"`
	SessionID           string                `json:"session_id"`
	UserID              string                `json:"user_id"`
	Reason              string                `json:"reason"`
	DepartmentIDs       []fact.DepartmentID   `json:"department_ids"`
	EvidenceIDs         []evidence.EvidenceID `json:"evidence_ids"`
	MissingRequirements []string              `json:"missing_requirements"`
	ConflictSummary     string                `json:"conflict_summary,omitempty"`
	Status              HITLStatus            `json:"status"`
	ReviewerID          string                `json:"reviewer,omitempty"`
	CreatedAt           time.Time             `json:"created_at"`
	ReviewedAt          *time.Time            `json:"reviewed_at,omitempty"`
}

type BusinessTrace struct {
	Start       graph.BusinessTraceStart    `json:"start"`
	Status      string                      `json:"status"`
	Outcome     graph.FinalOutcome          `json:"outcome"`
	ErrorCode   string                      `json:"error_code,omitempty"`
	Snapshot    graph.BusinessTraceSnapshot `json:"snapshot"`
	CompletedAt *time.Time                  `json:"completed_at,omitempty"`
}

type TraceEvent struct {
	TraceID      string                  `json:"trace_id"`
	Sequence     int                     `json:"sequence"`
	Type         graph.BusinessEventType `json:"type"`
	OccurredAt   time.Time               `json:"occurred_at"`
	DepartmentID fact.DepartmentID       `json:"department_id,omitempty"`
	Outcome      string                  `json:"outcome"`
	Payload      json.RawMessage         `json:"payload"`
}

type FeedbackType string

const (
	FeedbackHelpful    FeedbackType = "helpful"
	FeedbackNotHelpful FeedbackType = "not_helpful"
)

type FeedbackReason string

const (
	ReasonNone            FeedbackReason = ""
	ReasonIncorrect       FeedbackReason = "incorrect"
	ReasonIncomplete      FeedbackReason = "incomplete"
	ReasonOutdated        FeedbackReason = "outdated"
	ReasonWrongDepartment FeedbackReason = "wrong_department"
	ReasonCitationProblem FeedbackReason = "citation_problem"
	ReasonUnclear         FeedbackReason = "unclear"
	ReasonOther           FeedbackReason = "other"
)

type FeedbackInput struct {
	TraceID     string                `json:"trace_id"`
	ResponseID  string                `json:"response_id"`
	Type        FeedbackType          `json:"type"`
	Reason      FeedbackReason        `json:"reason,omitempty"`
	Comment     string                `json:"comment,omitempty"`
	Correction  string                `json:"correction,omitempty"`
	EvidenceIDs []evidence.EvidenceID `json:"evidence_ids,omitempty"`
	ClaimIDs    []string              `json:"claim_ids,omitempty"`
}

type Feedback struct {
	ID string `json:"id"`
	FeedbackInput
	SessionID string    `json:"session_id"`
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

type GapType string

const (
	GapIntent     GapType = "intent_gap"
	GapRetrieval  GapType = "retrieval_gap"
	GapKnowledge  GapType = "knowledge_gap"
	GapGeneration GapType = "generation_gap"
)

type Attribution struct {
	Gap        GapType `json:"gap"`
	Primary    bool    `json:"primary"`
	Confidence float64 `json:"confidence"`
	Source     string  `json:"source"`
	ReasonCode string  `json:"reason_code"`
}

type AttributionSignals struct {
	ExpectedIntent      graph.IntentType      `json:"expected_intent,omitempty"`
	ExpectedDepartments []fact.DepartmentID   `json:"expected_departments,omitempty"`
	ExpectedEvidenceIDs []evidence.EvidenceID `json:"expected_evidence_ids,omitempty"`
	KnowledgeExists     map[string]bool       `json:"knowledge_exists,omitempty"`
	GoldEvidenceExists  bool                  `json:"gold_evidence_exists"`
	GeneratedClaimWrong bool                  `json:"generated_claim_wrong"`
}

type AttributionModel interface {
	Classify(context.Context, BusinessTrace, Feedback, AttributionSignals) ([]Attribution, error)
}

type CandidateType string

const (
	CandidateIntentRoute     CandidateType = "intent_route"
	CandidateRetrieval       CandidateType = "retrieval"
	CandidateKnowledge       CandidateType = "knowledge_maintenance"
	CandidateSynthesisVerify CandidateType = "synthesis_verify"
)

type CandidateStatus string

const (
	CandidatePending     CandidateStatus = "candidate"
	CandidateReviewReady CandidateStatus = "review_ready"
	CandidateApproved    CandidateStatus = "approved"
	CandidateRejected    CandidateStatus = "rejected"
)

type StrategyCandidate struct {
	ID               string          `json:"id"`
	SourceFeedbackID string          `json:"source_feedback_id,omitempty"`
	Type             CandidateType   `json:"type"`
	Version          string          `json:"version"`
	ConfigurationRef string          `json:"configuration_ref"`
	Description      string          `json:"description"`
	Status           CandidateStatus `json:"status"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

type ReplayStatus string

const (
	ReplayCandidate ReplayStatus = "candidate"
	ReplayApproved  ReplayStatus = "approved"
	ReplayRejected  ReplayStatus = "rejected"
)

type ReplayPolicy string

const (
	ReplayHistorical    ReplayPolicy = "historical"
	ReplayCurrentPolicy ReplayPolicy = "current_policy"
)

type ReplayExpectations struct {
	RequiredFacts    []string                  `json:"required_facts,omitempty"`
	ForbiddenClaims  []string                  `json:"forbidden_claims,omitempty"`
	PermissionDenied bool                      `json:"permission_denied,omitempty"`
	Intent           graph.IntentType          `json:"intent,omitempty"`
	Departments      []fact.DepartmentID       `json:"departments,omitempty"`
	Requirements     []string                  `json:"requirements,omitempty"`
	EvidenceIDs      []evidence.EvidenceID     `json:"evidence_ids,omitempty"`
	DocumentIDs      []string                  `json:"document_ids,omitempty"`
	DocumentTitles   []string                  `json:"document_titles,omitempty"`
	Outcome          graph.FinalOutcome        `json:"outcome,omitempty"`
	ClaimIDs         []string                  `json:"claim_ids,omitempty"`
	Verification     graph.VerificationOutcome `json:"verification,omitempty"`
	CoverageComplete *bool                     `json:"coverage_complete,omitempty"`
}

type ReplayCase struct {
	ID               string                `json:"id"`
	SuiteName        string                `json:"suite_name"`
	SourceTraceID    string                `json:"source_trace_id,omitempty"`
	SourceFeedbackID string                `json:"source_feedback_id,omitempty"`
	Status           ReplayStatus          `json:"status"`
	Policy           ReplayPolicy          `json:"policy"`
	Query            string                `json:"query"`
	StructuredInput  graph.StructuredInput `json:"structured_input"`
	Principal        auth.Principal        `json:"principal"`
	SessionFocus     *session.Focus        `json:"session_focus,omitempty"`
	MemorySnapshot   []memory.Candidate    `json:"memory_snapshot,omitempty"`
	AsOf             time.Time             `json:"as_of"`
	Expectations     ReplayExpectations    `json:"expectations"`
	CreatedAt        time.Time             `json:"created_at"`
	UpdatedAt        time.Time             `json:"updated_at"`
}

type ReplayResult struct {
	Answer           string                    `json:"answer,omitempty"`
	CaseID           string                    `json:"case_id"`
	Passed           bool                      `json:"passed"`
	FailureReasons   []string                  `json:"failure_reasons"`
	Intent           graph.IntentType          `json:"intent"`
	Departments      []fact.DepartmentID       `json:"departments"`
	Requirements     []string                  `json:"requirements"`
	EvidenceIDs      []evidence.EvidenceID     `json:"evidence_ids"`
	DocumentIDs      []string                  `json:"document_ids"`
	DocumentTitles   []string                  `json:"document_titles"`
	Outcome          graph.FinalOutcome        `json:"outcome"`
	Verification     graph.VerificationOutcome `json:"verification"`
	CoverageComplete bool                      `json:"coverage_complete"`
	CitationValid    bool                      `json:"citation_valid"`
	ScopeViolations  int                       `json:"scope_violations"`
	ToolCalls        int                       `json:"tool_calls"`
	SynthesisRetries int                       `json:"synthesis_retries"`
	LatencyMS        int64                     `json:"latency_ms"`
}

type Comparison string

const (
	ComparisonImprovement Comparison = "improvement"
	ComparisonRegression  Comparison = "regression"
	ComparisonUnchanged   Comparison = "unchanged"
)

type GuardrailPolicy struct {
	RequireCandidatePass    bool  `json:"require_candidate_pass,omitempty"`
	NoCorrectnessRegression bool  `json:"no_correctness_regression"`
	CitationMustNotDrop     bool  `json:"citation_must_not_drop"`
	CoverageMustNotDrop     bool  `json:"coverage_must_not_drop"`
	MaxScopeViolations      int   `json:"max_scope_violations"`
	MaxLatencyIncreaseMS    int64 `json:"max_latency_increase_ms"`
	MaxToolCalls            int   `json:"max_tool_calls"`
}

type RegressionRun struct {
	ID               string             `json:"id"`
	SuiteName        string             `json:"suite_name"`
	SuiteVersion     string             `json:"suite_version"`
	BaselineVersion  string             `json:"baseline_version"`
	CandidateID      string             `json:"candidate_id,omitempty"`
	CandidateVersion string             `json:"candidate_version"`
	ModelConfig      map[string]string  `json:"model_config"`
	Policy           GuardrailPolicy    `json:"policy"`
	Status           string             `json:"status"`
	TotalCases       int                `json:"total_cases"`
	Improvements     int                `json:"improvements"`
	Regressions      int                `json:"regressions"`
	Unchanged        int                `json:"unchanged"`
	Passed           bool               `json:"passed"`
	Metrics          map[string]float64 `json:"metrics"`
	Latency          map[string]int64   `json:"latency"`
	StartedAt        time.Time          `json:"started_at"`
	CompletedAt      *time.Time         `json:"completed_at,omitempty"`
}

type RegressionResult struct {
	ID             string       `json:"id"`
	RunID          string       `json:"run_id"`
	CaseID         string       `json:"case_id"`
	Comparison     Comparison   `json:"comparison"`
	Baseline       ReplayResult `json:"baseline"`
	Candidate      ReplayResult `json:"candidate"`
	FailureReasons []string     `json:"failure_reasons"`
	CreatedAt      time.Time    `json:"created_at"`
}

type Store interface {
	CreateTrace(context.Context, graph.BusinessTraceStart) error
	AppendTraceEvent(context.Context, string, graph.BusinessTraceEvent) error
	CompleteTrace(context.Context, string, graph.BusinessTraceCompletion) error
	GetTrace(context.Context, string) (BusinessTrace, error)
	ListTraceEvents(context.Context, string) ([]TraceEvent, error)
	CreateFeedback(context.Context, Feedback, []Attribution) error
	GetFeedback(context.Context, string) (Feedback, []Attribution, error)
	CreateCandidate(context.Context, StrategyCandidate) error
	UpdateCandidateStatus(context.Context, string, CandidateStatus, time.Time) error
	GetCandidate(context.Context, string) (StrategyCandidate, error)
	CreateReplayCase(context.Context, ReplayCase) error
	UpdateReplayStatus(context.Context, string, ReplayStatus, time.Time) error
	ListReplayCases(context.Context, string, ReplayStatus) ([]ReplayCase, error)
	CreateRegressionRun(context.Context, RegressionRun) error
	SaveRegressionResult(context.Context, RegressionResult) error
	CompleteRegressionRun(context.Context, RegressionRun) error
	GetRegressionRun(context.Context, string) (RegressionRun, []RegressionResult, error)
}
