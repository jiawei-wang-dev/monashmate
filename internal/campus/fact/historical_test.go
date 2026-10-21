package fact

import (
	"strings"
	"testing"
	"time"
)

func TestHistoricalValidationQueryIsReadOnlyAndTimeBounded(t *testing.T) {
	asOf := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	query, arguments := buildHistoricalValidateChunksQuery([]string{"chunk-1"}, ValidationScope{
		AllowedDepartments: []DepartmentID{DepartmentZFXY}, AsOf: asOf,
	})
	for _, invariant := range []string{"v.status IN (?, ?)", "v.activated_at <= ?", "v.archived_at IS NULL OR v.archived_at > ?",
		"v.effective_at IS NULL OR v.effective_at <= ?", "v.expires_at IS NULL OR v.expires_at > ?"} {
		if !strings.Contains(query, invariant) {
			t.Fatalf("historical query missing %q: %s", invariant, query)
		}
	}
	for _, forbidden := range []string{"UPDATE ", "INSERT ", "DELETE "} {
		if strings.Contains(strings.ToUpper(query), forbidden) {
			t.Fatalf("historical query is not read-only: %s", query)
		}
	}
	if len(arguments) != 8 {
		t.Fatalf("argument count=%d, want 8", len(arguments))
	}
}
