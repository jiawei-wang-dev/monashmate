package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type storeStub struct {
	saved []Record
	items map[Type][]Record
}

func (s *storeStub) Save(_ context.Context, value Record) error {
	s.saved = append(s.saved, value)
	return nil
}

func (s *storeStub) Get(_ context.Context, id string) (Record, error) {
	for _, value := range s.saved {
		if value.ID == id {
			return value, nil
		}
	}
	return Record{}, ErrNotFound
}

func (s *storeStub) Delete(_ context.Context, id, userID string) error {
	for index, value := range s.saved {
		if value.ID == id && value.UserID == userID {
			s.saved = append(s.saved[:index], s.saved[index+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (s *storeStub) List(_ context.Context, kind Type, userID string, departments []string, limit int) ([]Record, error) {
	values := append([]Record(nil), s.items[kind]...)
	if len(values) > limit {
		values = values[:limit]
	}
	return values, nil
}

type validatorStub struct {
	valid map[string]fact.ValidatedChunk
}

func (v validatorStub) ValidateChunks(context.Context, []string, fact.ValidationScope) (map[string]fact.ValidatedChunk, error) {
	return v.valid, nil
}

func TestMemoryWriteOwnershipAndOrganizationPolicy(t *testing.T) {
	store := &storeStub{items: map[Type][]Record{}}
	service, _ := NewService(store, nil, Limits{Episodic: 3, User: 3, Organization: 3, MaxItemRunes: 200})
	now := time.Now().UTC()
	student := auth.Principal{UserID: "student-1", Role: auth.RoleStudent}
	other := baseRecord(now)
	other.UserID = "student-2"
	if err := service.PutUserMemory(context.Background(), student, other); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-user PutUserMemory error = %v", err)
	}
	organization := baseRecord(now)
	organization.Scope, organization.DepartmentID = ScopeDepartment, fact.DepartmentZFXY
	if err := service.PutOrganizationMemory(context.Background(), student, organization); !errors.Is(err, ErrForbidden) {
		t.Fatalf("student PutOrganizationMemory error = %v", err)
	}
	admin := auth.Principal{UserID: "admin-1", Role: auth.RoleDepartmentAdmin,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY})}
	if err := service.PutOrganizationMemory(context.Background(), admin, organization); err != nil {
		t.Fatal(err)
	}
	if len(store.saved) != 1 || store.saved[0].Type != TypeOrganization {
		t.Fatalf("saved = %#v", store.saved)
	}
	user := baseRecord(now)
	user.Key, user.Provenance = "language", Provenance{Type: ProvenanceExplicitUser}
	if err := service.PutUserMemory(context.Background(), student, user); err != nil {
		t.Fatal(err)
	}
	secret := baseRecord(now)
	secret.Key, secret.Content, secret.Provenance = "unsafe", "Bearer secret-token", Provenance{Type: ProvenanceExplicitUser}
	if err := service.PutUserMemory(context.Background(), student, secret); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("sensitive PutUserMemory error = %v", err)
	}
}

func TestDocumentDerivedOrganizationMemoryBecomesStale(t *testing.T) {
	now := time.Now().UTC()
	store := &storeStub{items: map[Type][]Record{TypeOrganization: {{ID: "org-stale", Type: TypeOrganization,
		Scope: ScopeDepartment, DepartmentID: fact.DepartmentZFXY, Content: "old deadline", Importance: .9,
		Provenance: Provenance{Type: ProvenanceDocumentDerived, SourceRefs: SourceRefs{DocumentID: "doc-1", VersionID: "version-old", ChunkID: "chunk-old"}},
		CreatedAt:  now, UpdatedAt: now}}}}
	service, _ := NewService(store, validatorStub{valid: map[string]fact.ValidatedChunk{}},
		Limits{Episodic: 2, User: 2, Organization: 2, MaxItemRunes: 200})
	principal := auth.Principal{UserID: "user-1", Role: auth.RoleStudent,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY})}
	candidates, err := service.Query(context.Background(), principal, Query{AllowedDepartments: []fact.DepartmentID{fact.DepartmentZFXY}, AsOf: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || !candidates[0].Stale || candidates[0].Valid {
		t.Fatalf("stale document memory = %#v", candidates)
	}
}

func TestMemoryIsCandidateNotEvidence(t *testing.T) {
	candidate := candidateFromRecord(Record{ID: "m1", Type: TypeUser, UserID: "u1", Scope: ScopeUser,
		Key: "language", Content: "Chinese", Provenance: Provenance{Type: ProvenanceExplicitUser}, CreatedAt: time.Now()}, "")
	if candidate.Type != TypeUser || !candidate.Valid || candidate.Provenance.Type != ProvenanceExplicitUser {
		t.Fatalf("candidate = %#v", candidate)
	}
}

func baseRecord(now time.Time) Record {
	return Record{UserID: "student-1", Scope: ScopeUser, Content: "Chinese", Importance: .8,
		Provenance: Provenance{Type: ProvenanceOrganization}, CreatedAt: now, UpdatedAt: now, Metadata: map[string]string{}}
}
