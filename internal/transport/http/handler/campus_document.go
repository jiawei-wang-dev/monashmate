package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	campusadmin "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/admin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/ingestion"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

type CampusDocumentExecutor interface {
	ListDocuments(context.Context, auth.Principal, fact.DepartmentID, fact.VersionStatus) ([]fact.DocumentSummary, error)
	GetDocument(context.Context, auth.Principal, string) (fact.DocumentSummary, error)
	Upload(context.Context, auth.Principal, campusadmin.UploadCommand) (ingestion.Result, error)
	GetJob(context.Context, auth.Principal, string) (fact.IngestionJob, error)
	UpdateStatus(context.Context, auth.Principal, string, fact.VersionStatus) error
}

const defaultCampusDocumentBytes = int64(20 << 20)

type campusVersionLister interface {
	ListDocumentVersions(context.Context, auth.Principal, string) ([]fact.DocumentVersion, error)
}

func (h *CampusDocument) Versions(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	lister, ok := h.executor.(campusVersionLister)
	if !ok {
		compat.Error(c, http.StatusServiceUnavailable, "version history unavailable")
		return
	}
	versions, err := lister.ListDocumentVersions(c.Request.Context(), principal, c.Param("id"))
	if err != nil {
		campusDocumentError(c, err)
		return
	}
	result := make([]gin.H, 0, len(versions))
	for _, v := range versions {
		result = append(result, gin.H{"id": v.ID, "document_id": v.DocumentID, "version": v.Version,
			"status": v.Status, "source_filename": v.SourceFilename, "effective_at": v.EffectiveAt,
			"expires_at": v.ExpiresAt, "supersedes_version_id": v.SupersedesVersionID,
			"created_at": v.CreatedAt, "activated_at": v.ActivatedAt, "archived_at": v.ArchivedAt})
	}
	compat.Success(c, http.StatusOK, result)
}

type CampusDocument struct {
	executor         CampusDocumentExecutor
	maxDocumentBytes int64
}

func NewCampusDocument(executor CampusDocumentExecutor, maximum ...int64) *CampusDocument {
	limit := defaultCampusDocumentBytes
	if len(maximum) > 0 && maximum[0] > 0 {
		limit = maximum[0]
	}
	return &CampusDocument{executor: executor, maxDocumentBytes: limit}
}

type documentResponse struct {
	EffectiveVersion *string         `json:"effective_version"`
	ID               string          `json:"_id"`
	DepartmentID     string          `json:"dept_id"`
	Title            string          `json:"title"`
	DocumentType     string          `json:"doc_type"`
	Version          string          `json:"version,omitempty"`
	Status           string          `json:"status"`
	EffectiveAt      any             `json:"effective_date"`
	ChunkCount       int             `json:"chunk_count"`
	VectorStatus     string          `json:"vector_status"`
	PipelineStages   []pipelineStage `json:"pipeline_stages"`
	Source           documentSource  `json:"source"`
	CreatedAt        any             `json:"created_at"`
	UpdatedAt        any             `json:"updated_at"`
	Chunks           []any           `json:"chunks,omitempty"`
}
type pipelineStage struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Done   bool   `json:"done"`
	Detail string `json:"detail,omitempty"`
}
type documentSource struct {
	FileName   string `json:"file_name"`
	UploadedBy string `json:"uploaded_by"`
	UploadedAt any    `json:"uploaded_at"`
}

func (h *CampusDocument) List(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	values, err := h.executor.ListDocuments(c.Request.Context(), principal, fact.ResolveDepartmentKey(c.Query("dept_id")), fact.VersionStatus(strings.TrimSpace(c.Query("status"))))
	if err != nil {
		campusDocumentError(c, err)
		return
	}
	response := make([]documentResponse, 0, len(values))
	for _, value := range values {
		response = append(response, mapDocument(value, false))
	}
	compat.Success(c, http.StatusOK, response)
}

func (h *CampusDocument) Get(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	value, err := h.executor.GetDocument(c.Request.Context(), principal, c.Param("id"))
	if err != nil {
		campusDocumentError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, mapDocument(value, true))
}

func (h *CampusDocument) Upload(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	// The multipart envelope is bounded before parsing; the ingestion service
	// independently enforces the actual file-content limit.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.maxDocumentBytes+(1<<20))
	file, err := c.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			compat.Error(c, http.StatusRequestEntityTooLarge, "document too large")
			return
		}
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	if file.Size > h.maxDocumentBytes {
		compat.Error(c, http.StatusRequestEntityTooLarge, "document too large")
		return
	}
	stream, err := file.Open()
	if err != nil {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	defer stream.Close()
	result, err := h.executor.Upload(c.Request.Context(), principal, campusadmin.UploadCommand{DocumentID: strings.TrimSpace(c.PostForm("document_id")), VersionLabel: strings.TrimSpace(c.PostForm("version")), DepartmentID: fact.ResolveDepartmentKey(c.PostForm("dept_id")), Filename: file.Filename, Content: stream})
	if err != nil {
		campusDocumentError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, gin.H{"queued": true, "job_id": result.OutboxEventID, "file_name": result.SourceFilename})
}

func (h *CampusDocument) Job(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	job, err := h.executor.GetJob(c.Request.Context(), principal, c.Param("job_id"))
	if err != nil {
		campusDocumentError(c, err)
		return
	}
	status := mapJobStatus(job.Status)
	result := gin.H{"document_id": job.DocumentID}
	if job.LastError != "" {
		result["error"] = "document processing failed"
	}
	compat.Success(c, http.StatusOK, gin.H{"_id": job.ID, "type": "document_ingest", "status": status, "result": result})
}

func (h *CampusDocument) UpdateStatus(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	var request struct {
		Status fact.VersionStatus `json:"status"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	if err := h.executor.UpdateStatus(c.Request.Context(), principal, c.Param("id"), request.Status); err != nil {
		campusDocumentError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, gin.H{"doc_id": c.Param("id"), "status": request.Status})
}

func mapDocument(value fact.DocumentSummary, includeChunks bool) documentResponse {
	ready := value.Version.Status == fact.VersionActive
	status := "queued"
	if ready {
		status = "ready"
	} else if value.Version.Status == fact.VersionFailed {
		status = "failed"
	}
	result := documentResponse{EffectiveVersion: value.EffectiveVersion, ID: value.Document.ID, DepartmentID: string(value.Document.DepartmentID), Title: value.Document.Title,
		DocumentType: value.Document.DocumentType, Version: value.Version.Version, Status: string(value.Version.Status), EffectiveAt: value.Version.EffectiveAt,
		ChunkCount: value.ChunkCount, VectorStatus: status, PipelineStages: []pipelineStage{{Key: "parse", Name: "文档解析", Done: true},
			{Key: "index", Name: "检索索引", Done: ready, Detail: fmtChunkCount(value.ChunkCount)}}, Source: documentSource{FileName: value.Version.SourceFilename,
			UploadedBy: "admin", UploadedAt: value.Version.CreatedAt}, CreatedAt: value.Document.CreatedAt, UpdatedAt: value.Document.UpdatedAt}
	if includeChunks {
		result.Chunks = []any{}
	}
	return result
}

func fmtChunkCount(count int) string {
	if count == 1 {
		return "1 chunk"
	}
	return fmt.Sprintf("%d chunks", count)
}
func mapJobStatus(status fact.OutboxStatus) string {
	switch status {
	case fact.OutboxPending:
		return "queued"
	case fact.OutboxProcessing:
		return "running"
	case fact.OutboxProcessed:
		return "completed"
	default:
		return "failed"
	}
}
func campusPrincipal(c *gin.Context) (auth.Principal, bool) {
	value, err := auth.PrincipalFromContext(c.Request.Context())
	if err != nil {
		compat.DomainError(c, err)
		return auth.Principal{}, false
	}
	return value, true
}
func campusDocumentError(c *gin.Context, err error) {
	if errors.Is(err, campusadmin.ErrInvalidArgument) || errors.Is(err, ingestion.ErrInvalidArgument) {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	if errors.Is(err, ingestion.ErrDocumentTooLarge) {
		compat.Error(c, http.StatusRequestEntityTooLarge, "document too large")
		return
	}
	compat.DomainError(c, err)
}
