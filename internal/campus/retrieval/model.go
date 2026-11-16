package retrieval

import (
	"errors"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

var (
	ErrInvalidArgument = errors.New("invalid campus retrieval argument")
	ErrUnavailable     = errors.New("campus retrieval unavailable")
)

type Mode string

const (
	ModeBM25   Mode = "bm25"
	ModeDense  Mode = "dense"
	ModeHybrid Mode = "hybrid"
)

type Config struct {
	Mode               Mode
	BM25TopK           int
	DenseTopK          int
	FusionTopK         int
	RerankTopK         int
	FinalTopN          int
	RRFK               int
	EmbeddingModel     string
	EmbeddingDimension int
}

type Request struct {
	Query              string
	AllowedDepartments []fact.DepartmentID
	AsOf               time.Time
	Mode               Mode
}

type SearchCandidate struct {
	ChunkID      string
	DocumentID   string
	VersionID    string
	DepartmentID fact.DepartmentID
	Title        string
	Content      string
	SectionPath  []string
	Score        float64
	Metadata     map[string]any
}

type RankedCandidate struct {
	SearchCandidate
	BM25Score      *float64
	BM25Rank       *int
	DenseScore     *float64
	DenseRank      *int
	RRFScore       float64
	RerankScore    *float64
	RerankProvider string
	RerankFallback string
}

type Result struct {
	ChunkID            string
	DocumentID         string
	VersionID          string
	SourceFilename     string
	DocumentType       string
	DocumentSourceType string
	VersionStatus      fact.VersionStatus
	DepartmentID       fact.DepartmentID
	Title              string
	Content            string
	SectionPath        []string
	ChunkIndex         int
	PageStart          *int
	PageEnd            *int
	ContentHash        string
	EffectiveAt        *time.Time
	ExpiresAt          *time.Time
	Metadata           map[string]any
	BM25Score          *float64
	BM25Rank           *int
	DenseScore         *float64
	DenseRank          *int
	RRFScore           float64
	RerankScore        *float64
	RerankProvider     string
	RerankFallback     string
	FactValidation     FactValidationProvenance
}

type FactValidationProvenance struct {
	Validated   bool      `json:"validated"`
	Validator   string    `json:"validator"`
	ValidatedAt time.Time `json:"validated_at"`
}

const FactValidatorMySQLBatch = "mysql_batch"

type Stats struct {
	RerankProvider      string
	RerankFallback      string
	RerankApplied       bool
	Mode                Mode
	BM25Count           int
	DenseCount          int
	FusionCount         int
	RerankCount         int
	PreValidationCount  int
	PostValidationCount int
	FactValidationTime  time.Duration
	TotalTime           time.Duration
}

type Response struct {
	Results []Result
	Stats   Stats
}
