package learning

import (
	"context"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type historicalReaderStub struct{ scope fact.ValidationScope }

func (s *historicalReaderStub) ValidateHistoricalChunks(_ context.Context, _ []string, scope fact.ValidationScope) (map[string]fact.ValidatedChunk, error) {
	s.scope = scope
	return map[string]fact.ValidatedChunk{}, nil
}

func TestHistoricalFactAdapterPreservesAsOfAndScope(t *testing.T) {
	reader := &historicalReaderStub{}
	adapter, err := NewHistoricalFactAdapter(reader)
	if err != nil {
		t.Fatal(err)
	}
	asOf := time.Date(2025, 4, 5, 0, 0, 0, 0, time.FixedZone("test", 10*60*60))
	_, err = adapter.ValidateChunks(context.Background(), auth.Principal{UserID: "student", Role: auth.RoleStudent,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY})}, []string{"chunk"}, asOf)
	if err != nil {
		t.Fatal(err)
	}
	if !reader.scope.AsOf.Equal(asOf) || len(reader.scope.AllowedDepartments) != 1 || reader.scope.AllowedDepartments[0] != fact.DepartmentZFXY {
		t.Fatalf("scope=%#v", reader.scope)
	}
}
