package retrieval

import (
	"context"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type CandidateStore interface {
	SearchBM25(context.Context, string, []fact.DepartmentID, int) ([]SearchCandidate, error)
	SearchDense(context.Context, []float32, []fact.DepartmentID, int) ([]SearchCandidate, error)
}

type FactValidator interface {
	ValidateChunks(context.Context, []string, fact.ValidationScope) (map[string]fact.ValidatedChunk, error)
}
