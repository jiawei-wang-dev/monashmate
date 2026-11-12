package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	campusadmin "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/admin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/ingestion"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

type documentExecutorStub struct{ value fact.DocumentSummary }

type versionDocumentExecutorStub struct {
	documentExecutorStub
	uploaded campusadmin.UploadCommand
	versions []fact.DocumentVersion
}

func (s *versionDocumentExecutorStub) Upload(_ context.Context, _ auth.Principal, command campusadmin.UploadCommand) (ingestion.Result, error) {
	s.uploaded = command
	return ingestion.Result{OutboxEventID: "job", SourceFilename: command.Filename}, nil
}

func (s *versionDocumentExecutorStub) ListDocumentVersions(context.Context, auth.Principal, string) ([]fact.DocumentVersion, error) {
	return s.versions, nil
}

func (s documentExecutorStub) ListDocuments(context.Context, auth.Principal, fact.DepartmentID, fact.VersionStatus) ([]fact.DocumentSummary, error) {
	return []fact.DocumentSummary{s.value}, nil
}

func TestCampusDocumentUploadRejectsOversizedMultipartBeforeExecutor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewCampusDocument(documentExecutorStub{}, 8)
	router := gin.New()
	router.POST("/api/v1/documents/upload", func(c *gin.Context) {
		principal := auth.Principal{UserID: "admin", Role: auth.RoleSystemAdmin, IsSystemAdmin: true,
			DepartmentScope: auth.NewDepartmentScope(true, nil)}
		c.Request = c.Request.WithContext(auth.ContextWithPrincipal(c.Request.Context(), principal))
		handler.Upload(c)
	})
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("dept_id", string(fact.DepartmentJWC)); err != nil {
		t.Fatal(err)
	}
	file, err := writer.CreateFormFile("file", "../../policy.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("more than eight bytes")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/documents/upload", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestCampusDocumentUploadPassesVersionFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	executor := &versionDocumentExecutorStub{}
	handler := NewCampusDocument(executor)
	router := gin.New()
	router.POST("/documents/upload", func(c *gin.Context) {
		principal := auth.Principal{UserID: "admin", Role: auth.RoleSystemAdmin, IsSystemAdmin: true}
		c.Request = c.Request.WithContext(auth.ContextWithPrincipal(c.Request.Context(), principal))
		handler.Upload(c)
	})
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range map[string]string{"dept_id": string(fact.DepartmentZFXY), "document_id": "doc", "version": "2.0"} {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	file, err := writer.CreateFormFile("file", "policy.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("revised policy")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/documents/upload", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || executor.uploaded.DocumentID != "doc" ||
		executor.uploaded.VersionLabel != "2.0" || executor.uploaded.DepartmentID != fact.DepartmentZFXY {
		t.Fatalf("status=%d command=%#v", response.Code, executor.uploaded)
	}
}
func (s documentExecutorStub) GetDocument(context.Context, auth.Principal, string) (fact.DocumentSummary, error) {
	return s.value, nil
}
func (s documentExecutorStub) Upload(context.Context, auth.Principal, campusadmin.UploadCommand) (ingestion.Result, error) {
	return ingestion.Result{}, nil
}
func (s documentExecutorStub) GetJob(context.Context, auth.Principal, string) (fact.IngestionJob, error) {
	return fact.IngestionJob{}, nil
}
func (s documentExecutorStub) UpdateStatus(context.Context, auth.Principal, string, fact.VersionStatus) error {
	return nil
}

func TestCampusDocumentListUsesFrozenEnvelopeShape(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	handler := NewCampusDocument(documentExecutorStub{value: fact.DocumentSummary{Document: fact.Document{ID: "doc-example", DepartmentID: fact.DepartmentZFXY, Title: "Policy", DocumentType: "docx", CreatedAt: now, UpdatedAt: now}, Version: fact.DocumentVersion{ID: "ver", DocumentID: "doc-example", Version: "1.0", Status: fact.VersionActive, SourceFilename: "policy.docx", CreatedAt: now}, ChunkCount: 6}})
	router := gin.New()
	router.GET("/api/v1/documents", func(c *gin.Context) {
		principal := auth.Principal{UserID: "admin", Role: auth.RoleSystemAdmin, IsSystemAdmin: true, DepartmentScope: auth.NewDepartmentScope(true, nil)}
		c.Request = c.Request.WithContext(auth.ContextWithPrincipal(c.Request.Context(), principal))
		handler.List(c)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/documents", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Code int              `json:"code"`
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != 0 || len(envelope.Data) != 1 || envelope.Data[0]["_id"] != "doc-example" || envelope.Data[0]["vector_status"] != "ready" {
		t.Fatalf("envelope=%#v", envelope)
	}
}

func TestCampusDocumentVersionsReturnsActiveAndPending(t *testing.T) {
	gin.SetMode(gin.TestMode)
	executor := &versionDocumentExecutorStub{versions: []fact.DocumentVersion{
		{ID: "pending", DocumentID: "doc", Version: "2.0", Status: fact.VersionPending},
		{ID: "active", DocumentID: "doc", Version: "1.0", Status: fact.VersionActive},
	}}
	handler := NewCampusDocument(executor)
	router := gin.New()
	router.GET("/documents/:id/versions", func(c *gin.Context) {
		principal := auth.Principal{UserID: "admin", Role: auth.RoleSystemAdmin, IsSystemAdmin: true}
		c.Request = c.Request.WithContext(auth.ContextWithPrincipal(c.Request.Context(), principal))
		handler.Versions(c)
	})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/documents/doc/versions", nil))
	var envelope struct {
		Data []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || len(envelope.Data) != 2 || envelope.Data[0].Status != "pending" || envelope.Data[1].Status != "active" {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

type campusFeedbackExecutorStub struct {
	input     learning.CompatibilityFeedbackInput
	principal auth.Principal
}

func (s *campusFeedbackExecutorStub) CreateCompatibilityFeedback(_ context.Context, principal auth.Principal, input learning.CompatibilityFeedbackInput) (string, error) {
	s.principal = principal
	s.input = input
	return input.Signal, nil
}

func (s *campusFeedbackExecutorStub) CreateCompatibilitySignal(_ context.Context, principal auth.Principal, input learning.CompatibilityFeedbackInput) (string, error) {
	s.principal, s.input = principal, input
	return input.Signal, nil
}

func TestCampusFeedbackUsesAuthenticatedPrincipal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	executor := &campusFeedbackExecutorStub{}
	handler := NewCampusFeedback(executor)
	router := gin.New()
	router.POST("/api/v1/feedback", func(c *gin.Context) {
		principal := auth.Principal{UserID: "owner", Role: auth.RoleStudent}
		c.Request = c.Request.WithContext(auth.ContextWithPrincipal(c.Request.Context(), principal))
		handler.Create(c)
	})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/feedback", bytes.NewBufferString(`{"session_id":"s","query":"q","answer":"a","signal":"up"}`))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || executor.principal.UserID != "owner" || executor.input.SessionID != "s" {
		t.Fatalf("status=%d principal=%#v input=%#v", recorder.Code, executor.principal, executor.input)
	}
}
