package evidence

import (
	"context"
	"errors"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

var ErrInvalidArgument = errors.New("invalid campus evidence argument")

type EvidenceID string

type SourceType string

const (
	SourceRetrieval          SourceType = "retrieval"
	SourceTool               SourceType = "tool"
	SourceOrganizationMemory SourceType = "organization_memory"
	SourceUserMemory         SourceType = "user_memory"
	SourceSystemRule         SourceType = "system_rule"
)

type EvidenceLevel string

const (
	EvidenceLevelHigh   EvidenceLevel = "high"
	EvidenceLevelMedium EvidenceLevel = "medium"
	EvidenceLevelLow    EvidenceLevel = "low"
)

type RejectReason string

const (
	RejectInvalidSource      RejectReason = "invalid_source"
	RejectInvalidVersion     RejectReason = "invalid_version"
	RejectScopeDenied        RejectReason = "scope_denied"
	RejectNotEffective       RejectReason = "not_effective"
	RejectExpired            RejectReason = "expired"
	RejectMissingProvenance  RejectReason = "missing_provenance"
	RejectContentMismatch    RejectReason = "content_mismatch"
	RejectBelowCitationLevel RejectReason = "below_citation_threshold"
	RejectDuplicate          RejectReason = "duplicate"
)

type Provenance struct {
	Method       string    `json:"method"`
	SourcePath   string    `json:"source_path,omitempty"`
	Validator    string    `json:"validator,omitempty"`
	Validated    bool      `json:"validated"`
	ValidatedAt  time.Time `json:"validated_at,omitempty"`
	ToolName     string    `json:"tool_name,omitempty"`
	ToolRunID    string    `json:"tool_run_id,omitempty"`
	ResultItemID string    `json:"result_item_id,omitempty"`
	ResourceID   string    `json:"resource_id,omitempty"`
	ObservedAt   time.Time `json:"observed_at,omitempty"`
}

type RetrievalScores struct {
	BM25Score   *float64 `json:"bm25_score,omitempty"`
	BM25Rank    *int     `json:"bm25_rank,omitempty"`
	DenseScore  *float64 `json:"dense_score,omitempty"`
	DenseRank   *int     `json:"dense_rank,omitempty"`
	RRFScore    float64  `json:"rrf_score,omitempty"`
	RerankScore *float64 `json:"rerank_score,omitempty"`
}

type RawEvidence struct {
	ID                 EvidenceID         `json:"id"`
	SourceType         SourceType         `json:"source_type"`
	SourceID           string             `json:"source_id"`
	DocumentID         string             `json:"document_id,omitempty"`
	VersionID          string             `json:"version_id,omitempty"`
	VersionStatus      fact.VersionStatus `json:"version_status,omitempty"`
	ChunkID            string             `json:"chunk_id,omitempty"`
	DepartmentID       fact.DepartmentID  `json:"department_id,omitempty"`
	DocumentType       string             `json:"document_type,omitempty"`
	DocumentSourceType string             `json:"document_source_type,omitempty"`
	Title              string             `json:"title"`
	Content            string             `json:"content"`
	SectionPath        []string           `json:"section_path,omitempty"`
	PageStart          *int               `json:"page_start,omitempty"`
	PageEnd            *int               `json:"page_end,omitempty"`
	EffectiveAt        *time.Time         `json:"effective_at,omitempty"`
	ExpiresAt          *time.Time         `json:"expires_at,omitempty"`
	ContentHash        string             `json:"content_hash,omitempty"`
	Provenance         []Provenance       `json:"provenance"`
	RetrievalScores    RetrievalScores    `json:"retrieval_scores"`
	RequirementKeys    []string           `json:"requirement_keys,omitempty"`
	Metadata           map[string]any     `json:"metadata,omitempty"`
}

type EvidenceScore struct {
	Relevance  float64 `json:"relevance"`
	Authority  float64 `json:"authority"`
	Freshness  float64 `json:"freshness"`
	Confidence float64 `json:"confidence"`
	Final      float64 `json:"final"`
}

type GovernedEvidence struct {
	RawEvidence
	Score   EvidenceScore `json:"score"`
	Level   EvidenceLevel `json:"level"`
	Citable bool          `json:"citable"`
}

type RejectedEvidence struct {
	Evidence RawEvidence  `json:"evidence"`
	Reason   RejectReason `json:"reason"`
	Detail   string       `json:"detail,omitempty"`
}

type CitationAllowlist map[EvidenceID]GovernedEvidence

type DisplayCitationMap map[string]EvidenceID

type CoverageRequirement struct {
	Key          string            `json:"key"`
	Description  string            `json:"description"`
	Required     bool              `json:"required"`
	DepartmentID fact.DepartmentID `json:"department_id,omitempty"`
}

type CoverageReport struct {
	Complete              bool                    `json:"complete"`
	Requirements          []CoverageRequirement   `json:"requirements"`
	Satisfied             []string                `json:"satisfied"`
	Missing               []string                `json:"missing"`
	OptionalMissing       []string                `json:"optional_missing"`
	EvidenceByRequirement map[string][]EvidenceID `json:"evidence_by_requirement"`
}

type ProcessRequest struct {
	Evidence           []RawEvidence
	AllowedDepartments []fact.DepartmentID
	AsOf               time.Time
	Requirements       []CoverageRequirement
}

type EvidenceReport struct {
	ValidEvidence     []GovernedEvidence `json:"valid_evidence"`
	RejectedEvidence  []RejectedEvidence `json:"rejected_evidence"`
	CitationAllowlist CitationAllowlist  `json:"citation_allowlist"`
	DisplayCitations  DisplayCitationMap `json:"display_citations"`
	Coverage          CoverageReport     `json:"coverage"`
}

type FactValidator interface {
	ValidateChunks(context.Context, []string, fact.ValidationScope) (map[string]fact.ValidatedChunk, error)
}

type ScoringPolicy struct {
	RelevanceWeight  float64
	AuthorityWeight  float64
	FreshnessWeight  float64
	ConfidenceWeight float64
	HighThreshold    float64
	MediumThreshold  float64
	MinimumCitable   EvidenceLevel
}

func DefaultScoringPolicy() ScoringPolicy {
	return ScoringPolicy{RelevanceWeight: .35, AuthorityWeight: .30, FreshnessWeight: .20,
		ConfidenceWeight: .15, HighThreshold: .80, MediumThreshold: .60, MinimumCitable: EvidenceLevelMedium}
}
