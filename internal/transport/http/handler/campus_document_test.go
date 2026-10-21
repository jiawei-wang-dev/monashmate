package handler

import (
	"bytes"
	"context"
	"encoding/json"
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

func (s documentExecutorStub) ListDocuments(context.Context, auth.Principal, fact.DepartmentID, fact.VersionStatus) ([]fact.DocumentSummary, error) {
	return []fact.DocumentSummary{s.value}, nil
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

type campusFeedbackExecutorStub struct {
	input     learning.CompatibilityFeedbackInput
	principal auth.Principal
}

func (s *campusFeedbackExecutorStub) CreateCompatibilityFeedback(_ context.Context, principal auth.Principal, input learning.CompatibilityFeedbackInput) (string, error) {
	s.principal = principal
	s.input = input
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
