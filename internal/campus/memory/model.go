package memory

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

var (
	ErrInvalidArgument = errors.New("invalid campus memory argument")
	ErrForbidden       = errors.New("campus memory operation forbidden")
	ErrUnavailable     = errors.New("campus memory store unavailable")
	ErrNotFound        = errors.New("campus memory not found")
)

type Type string

const (
	TypeEpisodic     Type = "episodic"
	TypeUser         Type = "user"
	TypeOrganization Type = "organization"
)

type Scope string

const (
	ScopeUser       Scope = "user"
	ScopeGlobal     Scope = "global"
	ScopeDepartment Scope = "department"
)

type ProvenanceType string

const (
	ProvenanceExplicitUser    ProvenanceType = "explicit_user"
	ProvenanceSession         ProvenanceType = "session"
	ProvenanceSystemSummary   ProvenanceType = "system_generated_summary"
	ProvenanceOrganization    ProvenanceType = "organization_curated"
	ProvenanceDocumentDerived ProvenanceType = "document_derived"
	ProvenanceToolDerived     ProvenanceType = "tool_derived"
)

type SourceRefs struct {
	DocumentID string `json:"document_id,omitempty"`
	VersionID  string `json:"version_id,omitempty"`
	ChunkID    string `json:"chunk_id,omitempty"`
	EvidenceID string `json:"evidence_id,omitempty"`
}

type Provenance struct {
	Type       ProvenanceType `json:"type"`
	ActorID    string         `json:"actor_id,omitempty"`
	SourceRefs SourceRefs     `json:"source_refs,omitempty"`
}

type Record struct {
	ID           string            `json:"id"`
	Type         Type              `json:"type"`
	UserID       string            `json:"user_id,omitempty"`
	Scope        Scope             `json:"scope"`
	DepartmentID fact.DepartmentID `json:"department_id,omitempty"`
	Key          string            `json:"key,omitempty"`
	Content      string            `json:"content"`
	Provenance   Provenance        `json:"provenance"`
	Importance   float64           `json:"importance"`
	Confidence   *float64          `json:"confidence,omitempty"`
	OccurredAt   *time.Time        `json:"occurred_at,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

type Candidate struct {
	ID           string            `json:"id"`
	Type         Type              `json:"type"`
	Owner        string            `json:"owner,omitempty"`
	Scope        Scope             `json:"scope"`
	Content      string            `json:"content"`
	DepartmentID fact.DepartmentID `json:"department_id,omitempty"`
	OccurredAt   *time.Time        `json:"occurred_at,omitempty"`
	CreatedAt    time.Time         `json:"created_at"`
	Importance   float64           `json:"importance"`
	Confidence   *float64          `json:"confidence,omitempty"`
	Relevance    float64           `json:"relevance"`
	Provenance   Provenance        `json:"provenance"`
	Keys         []string          `json:"keys,omitempty"`
	Stale        bool              `json:"stale"`
	Valid        bool              `json:"valid"`
	Truncated    bool              `json:"truncated"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

type Query struct {
	UserID             string
	AllowedDepartments []fact.DepartmentID
	Purpose            string
	AsOf               time.Time
	EpisodicLimit      int
	UserLimit          int
	OrganizationLimit  int
}

func (record Record) Validate(maxContent int) error {
	if strings.TrimSpace(record.ID) == "" || len(record.ID) > 64 || strings.TrimSpace(record.Content) == "" {
		return fmt.Errorf("%w: ID and content are required", ErrInvalidArgument)
	}
	if maxContent > 0 && len([]rune(record.Content)) > maxContent {
		return fmt.Errorf("%w: content exceeds configured limit", ErrInvalidArgument)
	}
	if record.Importance < 0 || record.Importance > 1 || record.CreatedAt.IsZero() || record.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: importance and timestamps are invalid", ErrInvalidArgument)
	}
	if record.Confidence != nil && (*record.Confidence < 0 || *record.Confidence > 1) {
		return fmt.Errorf("%w: confidence must be between zero and one", ErrInvalidArgument)
	}
	switch record.Type {
	case TypeEpisodic:
		if record.Scope != ScopeUser || record.UserID == "" || record.OccurredAt == nil {
			return fmt.Errorf("%w: episodic memory requires user scope and occurred_at", ErrInvalidArgument)
		}
	case TypeUser:
		if record.Scope != ScopeUser || record.UserID == "" || strings.TrimSpace(record.Key) == "" {
			return fmt.Errorf("%w: user memory requires owner and key", ErrInvalidArgument)
		}
	case TypeOrganization:
		if record.UserID != "" || record.Scope == ScopeDepartment && record.DepartmentID == "" ||
			record.Scope == ScopeGlobal && record.DepartmentID != "" || record.Scope != ScopeGlobal && record.Scope != ScopeDepartment {
			return fmt.Errorf("%w: invalid organization scope", ErrInvalidArgument)
		}
	default:
		return fmt.Errorf("%w: unsupported memory type", ErrInvalidArgument)
	}
	if record.Provenance.Type == "" {
		return fmt.Errorf("%w: provenance is required", ErrInvalidArgument)
	}
	if record.Provenance.Type == ProvenanceDocumentDerived && record.Provenance.SourceRefs.ChunkID == "" {
		return fmt.Errorf("%w: document-derived memory requires chunk identity", ErrInvalidArgument)
	}
	return nil
}
