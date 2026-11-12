package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/ingestion"
)

var ErrInvalidArgument = errors.New("invalid campus admin argument")

type FactService interface {
	ListDocumentSummaries(context.Context, []fact.DepartmentID, fact.VersionStatus) ([]fact.DocumentSummary, error)
	GetDocumentSummary(context.Context, string) (fact.DocumentSummary, error)
	GetIngestionJob(context.Context, string) (fact.IngestionJob, error)
	ArchiveActiveVersion(context.Context, string) error
}

type IngestionService interface {
	IngestDocument(context.Context, ingestion.Command) (ingestion.Result, error)
}

type Service struct {
	facts  FactService
	ingest IngestionService
	now    func() time.Time
}

func NewService(facts FactService, ingest IngestionService) (*Service, error) {
	if facts == nil || ingest == nil {
		return nil, fmt.Errorf("%w: fact and ingestion services are required", ErrInvalidArgument)
	}
	return &Service{facts: facts, ingest: ingest, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (s *Service) ListDocuments(ctx context.Context, principal auth.Principal, departmentID fact.DepartmentID,
	status fact.VersionStatus) ([]fact.DocumentSummary, error) {
	departments, err := managedDepartments(principal, departmentID)
	if err != nil {
		return nil, err
	}
	return s.facts.ListDocumentSummaries(ctx, departments, status)
}

func (s *Service) GetDocument(ctx context.Context, principal auth.Principal, id string) (fact.DocumentSummary, error) {
	value, err := s.facts.GetDocumentSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return fact.DocumentSummary{}, err
	}
	if err := auth.RequireDepartment(principal, value.Document.DepartmentID); err != nil && !auth.CanManageGlobalResource(principal) {
		return fact.DocumentSummary{}, err
	}
	return value, nil
}

type UploadCommand struct {
	DocumentID   string
	VersionLabel string
	DepartmentID fact.DepartmentID
	Filename     string
	Content      io.Reader
}

func (s *Service) ListDocumentVersions(ctx context.Context, principal auth.Principal, id string) ([]fact.DocumentVersion, error) {
	if _, err := s.GetDocument(ctx, principal, id); err != nil {
		return nil, err
	}
	store, ok := s.facts.(interface {
		ListDocumentVersions(context.Context, string) ([]fact.DocumentVersion, error)
	})
	if !ok {
		return nil, fact.ErrUnavailable
	}
	return store.ListDocumentVersions(ctx, strings.TrimSpace(id))
}

func (s *Service) Upload(ctx context.Context, principal auth.Principal, command UploadCommand) (ingestion.Result, error) {
	if err := auth.RequireDepartment(principal, command.DepartmentID); err != nil && !auth.CanManageGlobalResource(principal) {
		return ingestion.Result{}, err
	}
	filename := filepath.Base(strings.TrimSpace(command.Filename))
	title := strings.TrimSuffix(filename, filepath.Ext(filename))
	if filename == "" || title == "" || command.Content == nil {
		return ingestion.Result{}, ErrInvalidArgument
	}
	createDocument := strings.TrimSpace(command.DocumentID) == ""
	versionLabel := "1.0"
	supersedes := ""
	if !createDocument {
		versionLabel = strings.TrimSpace(command.VersionLabel)
		if versionLabel == "" {
			return ingestion.Result{}, ErrInvalidArgument
		}
		document, err := s.GetDocument(ctx, principal, command.DocumentID)
		if err != nil {
			return ingestion.Result{}, err
		}
		if document.Document.DepartmentID != command.DepartmentID {
			return ingestion.Result{}, auth.ErrForbidden
		}
		versions, err := s.ListDocumentVersions(ctx, principal, command.DocumentID)
		if err != nil {
			return ingestion.Result{}, err
		}
		for _, version := range versions {
			if version.Version == versionLabel {
				return ingestion.Result{}, ErrInvalidArgument
			}
			if version.Status == fact.VersionActive {
				supersedes = version.ID
			}
		}
	}
	return s.ingest.IngestDocument(ctx, ingestion.Command{CreateDocument: createDocument, DocumentID: strings.TrimSpace(command.DocumentID), DepartmentID: command.DepartmentID,
		Title: title, DocumentType: strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), "."), SourceType: "upload",
		VersionLabel: versionLabel, SupersedesVersionID: supersedes, SourceFilename: filename, Content: command.Content})
}

func (s *Service) GetJob(ctx context.Context, principal auth.Principal, id string) (fact.IngestionJob, error) {
	job, err := s.facts.GetIngestionJob(ctx, strings.TrimSpace(id))
	if err != nil {
		return fact.IngestionJob{}, err
	}
	document, err := s.facts.GetDocumentSummary(ctx, job.DocumentID)
	if err != nil {
		return fact.IngestionJob{}, err
	}
	if err := auth.RequireDepartment(principal, document.Document.DepartmentID); err != nil && !auth.CanManageGlobalResource(principal) {
		return fact.IngestionJob{}, err
	}
	return job, nil
}

func (s *Service) UpdateStatus(ctx context.Context, principal auth.Principal, id string, status fact.VersionStatus) error {
	document, err := s.GetDocument(ctx, principal, id)
	if err != nil {
		return err
	}
	if status != fact.VersionArchived {
		return ErrInvalidArgument
	}
	return s.facts.ArchiveActiveVersion(ctx, document.Document.ID)
}

func managedDepartments(principal auth.Principal, requested fact.DepartmentID) ([]fact.DepartmentID, error) {
	if !auth.HasPermission(principal, auth.PermissionManageDepartmentDocuments) {
		return nil, auth.ErrForbidden
	}
	if auth.CanManageGlobalResource(principal) {
		if requested != "" {
			return []fact.DepartmentID{requested}, nil
		}
		values := make([]fact.DepartmentID, 0, len(fact.FrozenDepartments()))
		for _, item := range fact.FrozenDepartments() {
			values = append(values, item.ID)
		}
		return values, nil
	}
	if requested != "" && !principal.DepartmentScope.Contains(requested) {
		return nil, auth.ErrForbidden
	}
	if requested != "" {
		return []fact.DepartmentID{requested}, nil
	}
	return append([]fact.DepartmentID(nil), principal.DepartmentScope.Departments...), nil
}
