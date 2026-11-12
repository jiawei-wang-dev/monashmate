package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/readiness"
	runtimemetrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

type CampusFeedbackExecutor interface {
	CreateCompatibilityFeedback(context.Context, auth.Principal, learning.CompatibilityFeedbackInput) (string, error)
	CreateCompatibilitySignal(context.Context, auth.Principal, learning.CompatibilityFeedbackInput) (string, error)
}

func (h *CampusFeedback) CreateImplicit(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	var request compat.CampusFeedbackRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	received, err := h.executor.CreateCompatibilitySignal(c.Request.Context(), principal, learning.CompatibilityFeedbackInput{
		SessionID: request.SessionID, Query: request.Query, Answer: request.Answer, Signal: request.Signal})
	if err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, gin.H{"received": received})
}

type CampusFeedback struct{ executor CampusFeedbackExecutor }

func NewCampusFeedback(executor CampusFeedbackExecutor) *CampusFeedback {
	return &CampusFeedback{executor: executor}
}
func (h *CampusFeedback) Create(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	if h.executor == nil {
		compat.Error(c, http.StatusServiceUnavailable, "campus feedback unavailable")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	var request compat.CampusFeedbackRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	received, err := h.executor.CreateCompatibilityFeedback(c.Request.Context(), principal, learning.CompatibilityFeedbackInput{
		SessionID: request.SessionID, Query: request.Query, Answer: request.Answer, Signal: request.Signal})
	if err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, gin.H{"received": received})
}

type CampusReviewExecutor interface {
	ListReviewReady(context.Context, auth.Principal) ([]learning.StrategyCandidate, error)
	Approve(context.Context, auth.Principal, string, string) (learning.ReleaseCandidate, error)
	Reject(context.Context, auth.Principal, string) error
}
type CampusReview struct{ executor CampusReviewExecutor }

func NewCampusReview(executor CampusReviewExecutor) *CampusReview {
	return &CampusReview{executor: executor}
}
func (h *CampusReview) List(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	values, err := h.executor.ListReviewReady(c.Request.Context(), principal)
	if err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, values)
}
func (h *CampusReview) Approve(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	var request struct {
		RegressionRunID string `json:"regression_run_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	value, err := h.executor.Approve(c.Request.Context(), principal, c.Param("id"), request.RegressionRunID)
	if err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, value)
}
func (h *CampusReview) Reject(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	if err := h.executor.Reject(c.Request.Context(), principal, c.Param("id")); err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, gin.H{"candidate_id": c.Param("id"), "status": learning.CandidateRejected})
}

type CampusHITLExecutor interface {
	List(context.Context, auth.Principal, learning.HITLStatus, int) ([]learning.HITLCase, error)
	Get(context.Context, auth.Principal, string) (learning.HITLCase, error)
	Review(context.Context, auth.Principal, string, learning.HITLStatus) error
	Resolve(context.Context, auth.Principal, string) error
}

type CampusHITL struct{ executor CampusHITLExecutor }

func NewCampusHITL(executor CampusHITLExecutor) *CampusHITL { return &CampusHITL{executor: executor} }

func (h *CampusHITL) List(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	values, err := h.executor.List(c.Request.Context(), principal, learning.HITLStatus(c.Query("status")), 100)
	if err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, values)
}
func (h *CampusHITL) Get(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	value, err := h.executor.Get(c.Request.Context(), principal, c.Param("id"))
	if err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, value)
}
func (h *CampusHITL) Review(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	var request struct {
		Status learning.HITLStatus `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	if err := h.executor.Review(c.Request.Context(), principal, c.Param("id"), request.Status); err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, gin.H{"case_id": c.Param("id"), "status": request.Status})
}
func (h *CampusHITL) Resolve(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	if err := h.executor.Resolve(c.Request.Context(), principal, c.Param("id")); err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, gin.H{"case_id": c.Param("id"), "status": learning.HITLResolved})
}

type CampusReadinessExecutor interface {
	Check(context.Context) readiness.Report
}
type CampusReadiness struct{ executor CampusReadinessExecutor }

func NewCampusReadiness(executor CampusReadinessExecutor) *CampusReadiness {
	return &CampusReadiness{executor: executor}
}
func (h *CampusReadiness) Handle(c *gin.Context) { h.respond(c, false) }

func (h *CampusReadiness) Release(c *gin.Context) { h.respond(c, true) }

func (h *CampusReadiness) respond(c *gin.Context, requireModelEvidence bool) {
	if h.executor == nil {
		c.JSON(http.StatusServiceUnavailable, readiness.Report{Ready: false})
		return
	}
	report := h.executor.Check(c.Request.Context())
	for _, check := range report.Checks {
		runtimemetrics.SetReadinessCheck(check.Name, check.Ready)
	}
	status := http.StatusOK
	if !report.Ready || (requireModelEvidence && !report.ModelReleaseReady) {
		status = http.StatusServiceUnavailable
	}
	c.JSON(status, report)
}

func campusLearningError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, learning.ErrInvalidArgument):
		compat.Error(c, http.StatusBadRequest, "invalid request")
	case errors.Is(err, learning.ErrForbidden):
		compat.Error(c, http.StatusForbidden, "forbidden")
	case errors.Is(err, learning.ErrNotFound):
		compat.Error(c, http.StatusNotFound, "not found")
	case errors.Is(err, learning.ErrReviewConflict):
		compat.Error(c, http.StatusConflict, "conflict")
	case errors.Is(err, learning.ErrHITLConflict):
		compat.Error(c, http.StatusConflict, "conflict")
	default:
		compat.Error(c, http.StatusInternalServerError, "internal error")
	}
}
