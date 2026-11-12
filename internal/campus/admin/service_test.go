package admin

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/ingestion"
)

type factStub struct {
	summaries []fact.DocumentSummary
	versions  []fact.DocumentVersion
	archived  string
}

func (s *factStub) ListDocumentVersions(context.Context, string) ([]fact.DocumentVersion, error) {
	return s.versions, nil
}

func (s *factStub) ListDocumentSummaries(context.Context, []fact.DepartmentID, fact.VersionStatus) ([]fact.DocumentSummary, error) {
	return s.summaries, nil
}
func (s *factStub) GetDocumentSummary(context.Context, string) (fact.DocumentSummary, error) {
	return s.summaries[0], nil
}
func (s *factStub) GetIngestionJob(context.Context, string) (fact.IngestionJob, error) {
	return fact.IngestionJob{DocumentID: s.summaries[0].Document.ID}, nil
}
func (s *factStub) ArchiveActiveVersion(_ context.Context, id string) error {
	s.archived = id
	return nil
}

type ingestStub struct{ command ingestion.Command }

func (s *ingestStub) IngestDocument(_ context.Context, command ingestion.Command) (ingestion.Result, error) {
	s.command = command
	return ingestion.Result{OutboxEventID: "job"}, nil
}

func TestDepartmentAdminCannotManageAnotherDepartment(t *testing.T) {
	facts := &factStub{summaries: []fact.DocumentSummary{{Document: fact.Document{ID: "doc", DepartmentID: fact.DepartmentZFXY}}}}
	service, err := NewService(facts, &ingestStub{})
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{UserID: "admin", Role: auth.RoleDepartmentAdmin,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY})}
	if _, err := service.ListDocuments(context.Background(), principal, fact.DepartmentHQAQ, ""); err != auth.ErrForbidden {
		t.Fatalf("cross-department list error=%v", err)
	}
	if _, err := service.Upload(context.Background(), principal, UploadCommand{DepartmentID: fact.DepartmentHQAQ,
		Filename: "policy.txt", Content: strings.NewReader("content")}); err == nil {
		t.Fatal("cross-department upload succeeded")
	}
}

func TestUploadDelegatesToIngestionAndArchiveDelegatesToFactService(t *testing.T) {
	facts := &factStub{summaries: []fact.DocumentSummary{{Document: fact.Document{ID: "doc", DepartmentID: fact.DepartmentZFXY}}}}
	ingest := &ingestStub{}
	service, err := NewService(facts, ingest)
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{UserID: "admin", Role: auth.RoleDepartmentAdmin,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY})}
	_, err = service.Upload(context.Background(), principal, UploadCommand{DepartmentID: fact.DepartmentZFXY,
		Filename: "policy.txt", Content: io.NopCloser(strings.NewReader("content"))})
	if err != nil {
		t.Fatal(err)
	}
	if !ingest.command.CreateDocument || ingest.command.SourceType != "upload" {
		t.Fatalf("command=%#v", ingest.command)
	}
	if err := service.UpdateStatus(context.Background(), principal, "doc", fact.VersionArchived); err != nil {
		t.Fatal(err)
	}
	if facts.archived != "doc" {
		t.Fatalf("archived=%q", facts.archived)
	}
}

func TestUploadNewVersionPreservesDocumentAndSupersedesActive(t *testing.T) {
	facts := &factStub{
		summaries: []fact.DocumentSummary{{Document: fact.Document{ID: "doc", DepartmentID: fact.DepartmentZFXY}}},
		versions: []fact.DocumentVersion{{ID: "pending", Version: "1.5", Status: fact.VersionPending},
			{ID: "active", Version: "1.0", Status: fact.VersionActive}},
	}
	ingest := &ingestStub{}
	service, err := NewService(facts, ingest)
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{UserID: "admin", Role: auth.RoleDepartmentAdmin,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY})}
	command := UploadCommand{DocumentID: "doc", DepartmentID: fact.DepartmentZFXY,
		VersionLabel: " 2.0 ", Filename: "policy.txt", Content: strings.NewReader("revised")}
	if _, err := service.Upload(context.Background(), principal, command); err != nil {
		t.Fatal(err)
	}
	if ingest.command.CreateDocument || ingest.command.DocumentID != "doc" ||
		ingest.command.VersionLabel != "2.0" || ingest.command.SupersedesVersionID != "active" {
		t.Fatalf("incorrect version command: %#v", ingest.command)
	}
	command.VersionLabel = " 1.5 "
	if _, err := service.Upload(context.Background(), principal, command); err != ErrInvalidArgument {
		t.Fatalf("duplicate version error = %v", err)
	}
	command.DepartmentID = fact.DepartmentHQAQ
	if _, err := service.Upload(context.Background(), principal, command); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("cross-department version error = %v", err)
	}
	otherDepartment := auth.Principal{UserID: "other", Role: auth.RoleDepartmentAdmin,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentHQAQ})}
	if _, err := service.ListDocumentVersions(context.Background(), otherDepartment, "doc"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("cross-department version history error = %v", err)
	}
}
