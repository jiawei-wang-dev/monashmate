package learning

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

// HistoricalFactAdapter provides replay-only access to versions that were
// active at AsOf. It never activates, archives, indexes, or writes facts.
type HistoricalFactAdapter struct{ reader fact.HistoricalReader }

func NewHistoricalFactAdapter(reader fact.HistoricalReader) (*HistoricalFactAdapter, error) {
	if reader == nil {
		return nil, fmt.Errorf("%w: historical fact reader is required", ErrInvalidArgument)
	}
	return &HistoricalFactAdapter{reader: reader}, nil
}

func (a *HistoricalFactAdapter) ValidateChunks(
	ctx context.Context,
	principal auth.Principal,
	chunkIDs []string,
	asOf time.Time,
) (map[string]fact.ValidatedChunk, error) {
	if asOf.IsZero() || len(chunkIDs) == 0 || strings.TrimSpace(principal.UserID) == "" {
		return nil, fmt.Errorf("%w: principal, chunk IDs, and as-of are required", ErrInvalidArgument)
	}
	departments := append([]fact.DepartmentID(nil), principal.DepartmentScope.Departments...)
	if principal.DepartmentScope.Global {
		for _, department := range fact.FrozenDepartments() {
			departments = append(departments, department.ID)
		}
	}
	if len(departments) == 0 {
		return map[string]fact.ValidatedChunk{}, nil
	}
	return a.reader.ValidateHistoricalChunks(ctx, chunkIDs, fact.ValidationScope{
		AllowedDepartments: departments, AsOf: asOf.UTC(),
	})
}
