package department

import (
	"context"
	"errors"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/agent/control"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	campuscontext "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/context"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

var (
	ErrInvalidConfig     = errors.New("invalid campus department configuration")
	ErrUnknownDepartment = errors.New("unknown campus department")
	ErrInvalidTask       = errors.New("invalid campus department task")
	ErrScopeDenied       = errors.New("campus department scope denied")
	ErrToolNotAllowed    = errors.New("campus department tool is not allowed")
	ErrToolNotFound      = errors.New("campus department tool not found")
	ErrModelUnavailable  = errors.New("campus department model is unavailable")
)

type DepartmentConfig struct {
	RefundStatusEnabled    bool
	GenerateSummary        bool
	DepartmentID           fact.DepartmentID
	Name                   string
	AllowedScope           []fact.DepartmentID
	ToolAllowlist          []string
	SkillInstructions      []string
	MaxSteps               int
	MaxToolCalls           int
	Timeout                time.Duration
	MaxConcurrentToolCalls int
	RetrievalMode          retrieval.Mode
	NoProgressLimit        int
}

type DepartmentTask struct {
	Operation Operation
	// RefundStatusLookup supports historical in-process task callers.

	RefundStatusLookup  bool
	TaskID              string
	DepartmentID        fact.DepartmentID
	UserID              string
	Principal           auth.Principal
	Query               string
	RequirementKeys     []string
	ToolRequirementKeys []string
	StructuredSlots     map[string]string
	AllowedDepartments  []fact.DepartmentID
	AsOf                time.Time
	ContextInput        campuscontext.Input
	TraceID             string
	ExecutionMode       string
	Metadata            map[string]any
}

type Status string

const (
	StatusSuccess          Status = "success"
	StatusPartial          Status = "partial"
	StatusFailed           Status = "failed"
	StatusTimeout          Status = "timeout"
	StatusDenied           Status = "denied"
	StatusNeedsHumanReview Status = "needs_human_review"
)

type StopReason string

const (
	StopCompleted         StopReason = "completed"
	StopMaxSteps          StopReason = "max_steps"
	StopMaxToolCalls      StopReason = "max_tool_calls"
	StopTimeout           StopReason = "timeout"
	StopDuplicateTool     StopReason = "duplicate_tool_call"
	StopCoverageSatisfied StopReason = "coverage_satisfied"
	StopNoProgress        StopReason = "no_progress"
	StopToolFailure       StopReason = "tool_failure"
	StopScopeDenied       StopReason = "scope_denied"
	StopCancelled         StopReason = "cancelled"
	StopInternalError     StopReason = "internal_error"
)

type SafeError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ToolRun struct {
	Tool          string        `json:"tool"`
	Status        string        `json:"status"`
	Duration      time.Duration `json:"duration"`
	ArgumentsHash string        `json:"arguments_hash,omitempty"`
	EvidenceAdded int           `json:"evidence_added"`
	ErrorCode     string        `json:"error_code,omitempty"`
}

type BudgetUsage struct {
	Steps         int           `json:"steps"`
	ToolCalls     int           `json:"tool_calls"`
	RepeatedCalls int           `json:"repeated_calls"`
	Elapsed       time.Duration `json:"elapsed"`
}

type RetrievalTrace struct {
	Mode           retrieval.Mode            `json:"mode"`
	ResultCount    int                       `json:"result_count"`
	ValidatedCount int                       `json:"validated_count"`
	Candidates     []RetrievalCandidateTrace `json:"candidates,omitempty"`
}

type RetrievalCandidateTrace struct {
	ChunkID      string            `json:"chunk_id"`
	DocumentID   string            `json:"document_id"`
	VersionID    string            `json:"version_id"`
	DepartmentID fact.DepartmentID `json:"department_id"`
	BM25Rank     *int              `json:"bm25_rank,omitempty"`
	BM25Score    *float64          `json:"bm25_score,omitempty"`
	DenseRank    *int              `json:"dense_rank,omitempty"`
	DenseScore   *float64          `json:"dense_score,omitempty"`
	RRFScore     float64           `json:"rrf_score,omitempty"`
	RerankScore  *float64          `json:"rerank_score,omitempty"`
	Accepted     bool              `json:"accepted"`
}

type BusinessTrace struct {
	SummaryGenerated   bool                        `json:"summary_generated"`
	SummaryEvidenceIDs []evidence.EvidenceID       `json:"summary_evidence_ids,omitempty"`
	ModelCalls         int                         `json:"model_calls"`
	TaskID             string                      `json:"task_id"`
	DepartmentID       fact.DepartmentID           `json:"department_id"`
	Retrieval          RetrievalTrace              `json:"retrieval"`
	EvidenceIDs        []evidence.EvidenceID       `json:"evidence_ids"`
	CoverageBefore     evidence.CoverageReport     `json:"coverage_before"`
	ToolRuns           []ToolRun                   `json:"tool_runs"`
	EvidenceAdded      []evidence.EvidenceID       `json:"evidence_added"`
	RejectedEvidence   []evidence.RejectedEvidence `json:"rejected_evidence,omitempty"`
	CoverageAfter      evidence.CoverageReport     `json:"coverage_after"`
	StopReason         StopReason                  `json:"stop_reason"`
	Status             Status                      `json:"status"`
}

type DepartmentResult struct {
	Business            *BusinessResult             `json:"-"`
	RefundDemo          *RefundDemo                 `json:"-"`
	RefundStatus        string                      `json:"-"`
	SummaryGenerated    bool                        `json:"summary_generated"`
	SummaryEvidenceIDs  []evidence.EvidenceID       `json:"summary_evidence_ids,omitempty"`
	DepartmentID        fact.DepartmentID           `json:"department_id"`
	TaskID              string                      `json:"task_id"`
	Status              Status                      `json:"status"`
	Summary             string                      `json:"summary"`
	Evidence            []evidence.GovernedEvidence `json:"evidence"`
	CitationAllowlist   evidence.CitationAllowlist  `json:"citation_allowlist"`
	Missing             []string                    `json:"missing"`
	RequirementCoverage evidence.CoverageReport     `json:"requirement_coverage"`
	ToolRuns            []ToolRun                   `json:"tool_runs"`
	StopReason          StopReason                  `json:"stop_reason"`
	Usage               BudgetUsage                 `json:"usage"`
	Error               *SafeError                  `json:"error,omitempty"`
	Latency             time.Duration               `json:"latency"`
	Trace               BusinessTrace               `json:"trace"`
}

type FanoutStatus string

const (
	FanoutSuccess   FanoutStatus = "success"
	FanoutPartial   FanoutStatus = "partial"
	FanoutFailed    FanoutStatus = "failed"
	FanoutCancelled FanoutStatus = "cancelled"
)

type FanoutResult struct {
	Status  FanoutStatus       `json:"status"`
	Results []DepartmentResult `json:"results"`
	Latency time.Duration      `json:"latency"`
}

type Retriever interface {
	Retrieve(context.Context, retrieval.Request) (retrieval.Response, error)
}

type EvidenceProcessor interface {
	Process(context.Context, evidence.ProcessRequest) (evidence.EvidenceReport, error)
}

type ContextAssembler interface {
	Build(campuscontext.Input) (campuscontext.Bundle, error)
}

func budgetUsage(snapshot control.BudgetSnapshot) BudgetUsage {
	return BudgetUsage{Steps: snapshot.AgentSteps, ToolCalls: snapshot.ToolCalls,
		RepeatedCalls: snapshot.RepeatedCalls, Elapsed: snapshot.Elapsed}
}
