package campusgraph

import (
	"context"
	"errors"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	campuscontext "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/context"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

var (
	ErrInvalidConfig = errors.New("invalid campus global graph configuration")
	ErrInvalidInput  = errors.New("invalid campus global graph input")
	ErrUnavailable   = errors.New("campus global graph unavailable")
)

type IntentType string

const (
	IntentKnowledgeQuery        IntentType = "knowledge_query"
	IntentMultiDepartmentQuery  IntentType = "multi_department_query"
	IntentClarificationResponse IntentType = "clarification_response"
	IntentFallback              IntentType = "fallback"
)

type IntentDecision string

const (
	DecisionProceed  IntentDecision = "proceed"
	DecisionClarify  IntentDecision = "clarify"
	DecisionFallback IntentDecision = "fallback"
)

type StructuredInput struct {
	IntentType           IntentType          `json:"intent_type,omitempty"`
	Domain               string              `json:"domain,omitempty"`
	Action               string              `json:"action,omitempty"`
	Slots                map[string]string   `json:"slots,omitempty"`
	RequestedDepartments []fact.DepartmentID `json:"requested_departments,omitempty"`
	HighRisk             bool                `json:"high_risk,omitempty"`
	Metadata             map[string]string   `json:"metadata,omitempty"`
}

type Request struct {
	RequestID       string            `json:"request_id"`
	SessionID       string            `json:"session_id"`
	Principal       auth.Principal    `json:"principal"`
	RawQuery        string            `json:"raw_query"`
	StructuredInput StructuredInput   `json:"structured_input"`
	AsOf            time.Time         `json:"as_of"`
	TraceMetadata   map[string]string `json:"trace_metadata,omitempty"`
	ExecutionMode   ExecutionMode     `json:"execution_mode,omitempty"`
	Replay          *ReplaySnapshot   `json:"-"`
	BusinessTraceID string            `json:"-"`
	ResponseID      string            `json:"-"`
}

type ReplaySnapshot struct {
	UseEvidenceExcerpts bool               `json:"-"`
	SessionFocus        *session.Focus     `json:"session_focus,omitempty"`
	MemoryCandidates    []memory.Candidate `json:"memory_candidates,omitempty"`
}

type IntentProposal struct {
	Type          IntentType        `json:"type"`
	Domain        string            `json:"domain,omitempty"`
	Action        string            `json:"action,omitempty"`
	Slots         map[string]string `json:"slots,omitempty"`
	Entities      IntentEntities    `json:"entities,omitempty"`
	RequiredSlots []string          `json:"required_slots,omitempty"`
	Confidence    float64           `json:"confidence"`
	ReasonCode    string            `json:"reason_code,omitempty"`
}

// IntentEntities 只承载从用户输入中提取的业务实体，不包含权限或授权决策。
type IntentEntities struct {
	Departments []fact.DepartmentID `json:"departments,omitempty"`
	Document    string              `json:"document,omitempty"`
	Date        string              `json:"date,omitempty"`
	Location    string              `json:"location,omitempty"`
	Keywords    []string            `json:"keywords,omitempty"`
}

type IntentResult struct {
	Type          IntentType        `json:"type"`
	Domain        string            `json:"domain,omitempty"`
	Action        string            `json:"action,omitempty"`
	Slots         map[string]string `json:"slots"`
	Entities      IntentEntities    `json:"entities,omitempty"`
	RequiredSlots []string          `json:"required_slots,omitempty"`
	MissingSlots  []string          `json:"missing_slots,omitempty"`
	Decision      IntentDecision    `json:"decision"`
	Confidence    float64           `json:"confidence"`
	ReasonCode    string            `json:"reason_code,omitempty"`
}

type Clarification struct {
	Question     string   `json:"question"`
	MissingSlots []string `json:"missing_slots"`
}

type RouteProposal struct {
	Departments  []fact.DepartmentID            `json:"departments"`
	Requirements []evidence.CoverageRequirement `json:"requirements"`
	Confidence   float64                        `json:"confidence"`
	Reasons      []string                       `json:"reasons,omitempty"`
}

type RouteResult struct {
	DepartmentIDs   []fact.DepartmentID `json:"department_ids"`
	DepartmentNames []string            `json:"department_names"`
	MatchedBy       string              `json:"matched_by"`
	Confidence      float64             `json:"confidence"`
	Reasons         []string            `json:"reasons,omitempty"`
	Rejected        []RouteRejection    `json:"rejected,omitempty"`
}

type RouteRejection struct {
	DepartmentID fact.DepartmentID `json:"department_id"`
	Reason       string            `json:"reason"`
}

type ClaimType string

const (
	ClaimFactual    ClaimType = "factual"
	ClaimNonFactual ClaimType = "non_factual"
)

type Claim struct {
	ClaimID         string                `json:"claim_id"`
	Type            ClaimType             `json:"type"`
	Text            string                `json:"text"`
	EvidenceIDs     []evidence.EvidenceID `json:"evidence_ids,omitempty"`
	RequirementKeys []string              `json:"requirement_keys,omitempty"`
}

type AnswerDraft struct {
	AnswerText          string                `json:"answer_text"`
	Claims              []Claim               `json:"claims"`
	UsedEvidenceIDs     []evidence.EvidenceID `json:"used_evidence_ids"`
	MissingRequirements []string              `json:"missing_requirements,omitempty"`
	Confidence          float64               `json:"confidence"`
	Warnings            []string              `json:"warnings,omitempty"`
}

type VerificationOutcome string

const (
	VerificationPass    VerificationOutcome = "PASS"
	VerificationRetry   VerificationOutcome = "RETRY"
	VerificationHITL    VerificationOutcome = "HITL"
	VerificationLimited VerificationOutcome = "LIMITED_RESPONSE"
	VerificationFail    VerificationOutcome = "FAIL"
)

type VerificationIssue struct {
	Code       string              `json:"code"`
	Message    string              `json:"message"`
	ClaimID    string              `json:"claim_id,omitempty"`
	EvidenceID evidence.EvidenceID `json:"evidence_id,omitempty"`
	Blocking   bool                `json:"blocking"`
}

type VerificationResult struct {
	Outcome           VerificationOutcome `json:"outcome"`
	Passed            bool                `json:"passed"`
	Score             float64             `json:"score"`
	Issues            []VerificationIssue `json:"issues"`
	RetryReason       string              `json:"retry_reason,omitempty"`
	SupportedClaims   []string            `json:"supported_claims,omitempty"`
	UnsupportedClaims []string            `json:"unsupported_claims,omitempty"`
}

type RetryState struct {
	SynthesisRetries  int    `json:"synthesis_retries"`
	DepartmentRetries int    `json:"department_retries"`
	LastReason        string `json:"last_reason,omitempty"`
}

type HITLResult struct {
	Reason              string                        `json:"reason"`
	RelevantEvidenceIDs []evidence.EvidenceID         `json:"relevant_evidence_ids,omitempty"`
	MissingRequirements []string                      `json:"missing_requirements,omitempty"`
	ConflictSummary     string                        `json:"conflict_summary,omitempty"`
	DepartmentResults   []department.DepartmentResult `json:"department_results"`
	Trace               GlobalTraceData               `json:"trace"`
}

type FinalOutcome string

const (
	OutcomeAnswered      FinalOutcome = "answered"
	OutcomeClarification FinalOutcome = "needs_clarification"
	OutcomeFallback      FinalOutcome = "fallback"
	OutcomeLimited       FinalOutcome = "limited"
	OutcomeHITL          FinalOutcome = "needs_human_review"
	OutcomeFailed        FinalOutcome = "failed"
)

type Citation struct {
	DisplayID     string              `json:"display_id"`
	EvidenceID    evidence.EvidenceID `json:"evidence_id"`
	DocumentID    string              `json:"document_id,omitempty"`
	DocumentTitle string              `json:"document_title,omitempty"`
	DepartmentID  fact.DepartmentID   `json:"department_id,omitempty"`
	ChunkIndex    int                 `json:"chunk_index"`
	SectionPath   []string            `json:"section_path,omitempty"`
	Snippet       string              `json:"snippet"`
	SourceURL     string              `json:"source_url,omitempty"`
	ReviewedAt    string              `json:"reviewed_at,omitempty"`
	CampusScope   string              `json:"campus_scope,omitempty"`
	Authority     string              `json:"authority,omitempty"`
}

type CampusFinalResult struct {
	TraceID        string              `json:"trace_id,omitempty"`
	ResponseID     string              `json:"response_id,omitempty"`
	Outcome        FinalOutcome        `json:"outcome"`
	SessionID      string              `json:"session_id"`
	Answer         string              `json:"answer"`
	Citations      []Citation          `json:"citations"`
	DepartmentIDs  []fact.DepartmentID `json:"department_ids"`
	Confidence     float64             `json:"confidence"`
	IntentType     IntentType          `json:"intent_type"`
	Verification   VerificationResult  `json:"verification"`
	RetrievedCount int                 `json:"retrieved_count"`
	Route          *RouteResult        `json:"route,omitempty"`
	HITL           *HITLResult         `json:"hitl,omitempty"`
	Trace          GlobalTraceData     `json:"trace"`
}

type DegradedFlags struct {
	SessionUnavailable bool     `json:"session_unavailable"`
	MemoryUnavailable  bool     `json:"memory_unavailable"`
	DepartmentPartial  bool     `json:"department_partial"`
	TraceUnavailable   bool     `json:"trace_unavailable"`
	Reasons            []string `json:"reasons,omitempty"`
}

type TraceEvent struct {
	Node       string            `json:"node"`
	Outcome    string            `json:"outcome"`
	Duration   time.Duration     `json:"duration"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

type GlobalTraceData struct {
	DepartmentSummaries []DepartmentSummary                     `json:"department_summaries,omitempty"`
	IntentOutcome       string                                  `json:"intent_outcome,omitempty"`
	Route               *RouteResult                            `json:"route,omitempty"`
	Requirements        []evidence.CoverageRequirement          `json:"requirements,omitempty"`
	DepartmentStatuses  map[fact.DepartmentID]department.Status `json:"department_statuses,omitempty"`
	EvidenceIDs         []evidence.EvidenceID                   `json:"evidence_ids,omitempty"`
	Coverage            evidence.CoverageReport                 `json:"coverage"`
	Degraded            DegradedFlags                           `json:"degraded"`
	SynthesisCalls      int                                     `json:"synthesis_calls"`
	ToolCalls           int                                     `json:"tool_calls"`
	Verification        VerificationResult                      `json:"verification"`
	Retry               RetryState                              `json:"retry"`
	FinalOutcome        FinalOutcome                            `json:"final_outcome,omitempty"`
	Events              []TraceEvent                            `json:"events,omitempty"`
	Metadata            map[string]string                       `json:"metadata,omitempty"`
}

// CampusGraphState is per-run Eino local state. Its core business fields are
// typed; arbitrary maps are limited to explicitly non-authoritative metadata.
type CampusGraphState struct {
	RequestID             string
	SessionID             string
	Principal             auth.Principal
	RawQuery              string
	StructuredInput       StructuredInput
	RestoredSessionFocus  session.Focus
	SessionFocusAvailable bool
	Intent                IntentResult
	Slots                 map[string]string
	Clarification         *Clarification
	CoverageRequirements  []evidence.CoverageRequirement
	DepartmentTasks       []department.DepartmentTask
	DepartmentResults     []department.DepartmentResult
	MemoryCandidates      []memory.Candidate
	AggregatedEvidence    evidence.EvidenceReport
	RejectedEvidence      []evidence.RejectedEvidence
	Coverage              evidence.CoverageReport
	ContextBundle         campuscontext.Bundle
	AnswerDraft           AnswerDraft
	Verification          VerificationResult
	RetryState            RetryState
	FinalResult           CampusFinalResult
	DegradedFlags         DegradedFlags
	TraceMetadata         GlobalTraceData
	Route                 *RouteResult
	ResolvedSkills        []string
	AsOf                  time.Time
	SynthesisFailure      string
	ExecutionMode         ExecutionMode
	Replay                *ReplaySnapshot
	BusinessTraceID       string
	ResponseID            string
	StartedAt             time.Time
}

type IntentModel interface {
	Recognize(context.Context, IntentModelInput) (IntentProposal, error)
}

type IntentModelInput struct {
	Query              string
	Structured         StructuredInput
	SessionIntent      string
	SessionDepartments []fact.DepartmentID
	SessionTopic       string
	SessionSlots       map[string]string
	PendingQuestion    string
}

type RouteModel interface {
	Plan(context.Context, RouteModelInput) (RouteProposal, error)
}

type RouteModelInput struct {
	Query       string
	Intent      IntentResult
	Structured  StructuredInput
	Departments []fact.Department
}

type SynthesisModel interface {
	Generate(context.Context, SynthesisInput) (AnswerDraft, error)
}

// DepartmentSummary is a model-produced hint, never a substitute for facts.
type DepartmentSummary struct {
	DepartmentID     fact.DepartmentID     `json:"department_id"`
	Summary          string                `json:"summary"`
	EvidenceIDs      []evidence.EvidenceID `json:"evidence_ids"`
	NonAuthoritative bool                  `json:"non_authoritative"`
	Sources          []Citation            `json:"sources"`
}
type SynthesisInput struct {
	DepartmentSummaries []DepartmentSummary            `json:"department_summaries,omitempty"`
	Question            string                         `json:"question"`
	Intent              IntentResult                   `json:"intent"`
	Context             campuscontext.Bundle           `json:"context"`
	AllowedEvidenceIDs  []evidence.EvidenceID          `json:"allowed_evidence_ids"`
	Requirements        []evidence.CoverageRequirement `json:"requirements"`
}

type SemanticSupport string

const (
	SemanticSupported   SemanticSupport = "supported"
	SemanticUnsupported SemanticSupport = "unsupported"
	SemanticUncertain   SemanticSupport = "uncertain"
)

type SemanticFactJudge interface {
	Judge(context.Context, Claim, []evidence.GovernedEvidence) (SemanticSupport, error)
}

type SessionService interface {
	Load(context.Context, string, string) (session.Focus, error)
	Merge(context.Context, string, string, session.Patch, session.Patch) (session.Focus, error)
}

type MemoryService interface {
	Query(context.Context, auth.Principal, memory.Query) ([]memory.Candidate, error)
}

type DepartmentFanout interface {
	Run(context.Context, []department.DepartmentTask) (department.FanoutResult, error)
}

type ContextAssembler interface {
	Build(campuscontext.Input) (campuscontext.Bundle, error)
}

type DepartmentConfigRegistry interface {
	Resolve(fact.DepartmentID) (department.DepartmentConfig, error)
	Departments() []fact.DepartmentID
}

type EpisodicHook interface {
	Append(context.Context, auth.Principal, CampusFinalResult) error
}

type VerificationPolicy struct {
	HITLOnHighRiskMissing   bool
	HITLOnConflict          bool
	HITLOnSemanticUncertain bool
}

type GlobalRetryBudget struct {
	MaxSynthesisRetries  int
	MaxDepartmentRetries int
}

type Config struct {
	PreferCorroboratedTopicRoute bool
	Timeout                      time.Duration
	IntentConfidence             IntentConfidencePolicy
	RetryBudget                  GlobalRetryBudget
	VerificationPolicy           VerificationPolicy
	MemoryLimits                 memory.Query
	BusinessTrace                BusinessTraceRecorder
	StrategyVersions             StrategyVersions
	TraceRetention               time.Duration
	Now                          func() time.Time
}

type IntentConfidencePolicy struct {
	High   float64
	Medium float64
}
