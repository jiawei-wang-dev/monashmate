package context

import (
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
)

const (
	PriorityHardRule     = 1
	PriorityCurrentInput = 2
	PriorityEvidence     = 3
	PrioritySkill        = 4
	PrioritySession      = 5
	PriorityEpisodic     = 6
	PriorityUserMemory   = 7
	PriorityOrganization = 8
)

type Item struct {
	ID               string            `json:"id,omitempty"`
	Content          string            `json:"content"`
	Priority         int               `json:"priority"`
	SourceType       string            `json:"source_type"`
	DepartmentID     string            `json:"department_id,omitempty"`
	NonAuthoritative bool              `json:"non_authoritative"`
	Truncated        bool              `json:"truncated"`
	Metadata         map[string]string `json:"metadata,omitempty"`
}

type Bundle struct {
	Rules              []Item                  `json:"rules"`
	Query              Item                    `json:"query"`
	Slots              map[string]string       `json:"slots"`
	Evidence           []Item                  `json:"evidence"`
	Skills             []Item                  `json:"skills"`
	Session            []Item                  `json:"session"`
	EpisodicMemory     []Item                  `json:"episodic_memory"`
	UserMemory         []Item                  `json:"user_memory"`
	OrganizationMemory []Item                  `json:"organization_memory"`
	Coverage           evidence.CoverageReport `json:"coverage"`
	Trace              Trace                   `json:"trace"`
}

type Trace struct {
	PriorityOrder      []string              `json:"priority_order"`
	SessionFieldsUsed  []string              `json:"session_fields_used"`
	MemoryIDsUsed      []string              `json:"memory_ids_used"`
	MemoryTypesUsed    []memory.Type         `json:"memory_types_used"`
	FilteredReasons    map[string]string     `json:"filtered_reasons"`
	TrimmedByType      map[string]int        `json:"trimmed_by_type"`
	EvidenceIDs        []evidence.EvidenceID `json:"evidence_ids"`
	CoverageComplete   bool                  `json:"coverage_complete"`
	CoverageMissing    []string              `json:"coverage_missing"`
	InputCharacters    int                   `json:"input_characters"`
	OutputCharacters   int                   `json:"output_characters"`
	RequiredOverBudget bool                  `json:"required_over_budget"`
	Degraded           bool                  `json:"degraded"`
	DegradedReasons    []string              `json:"degraded_reasons,omitempty"`
	BuiltAt            time.Time             `json:"built_at"`
}

type Input struct {
	HardRules         []string
	ProtectedKeys     []string
	SecurityScope     []string
	CurrentQuery      string
	CurrentSlots      map[string]string
	EvidenceReport    evidence.EvidenceReport
	SkillInstructions []string
	SessionFocus      *session.Focus
	Memories          []memory.Candidate
	OptionalFailures  []string
}

type Config struct {
	MaxCharacters      int
	SingleItemMaxRunes int
}
