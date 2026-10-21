package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/readiness"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

type CampusFeedbackExecutor interface {
	CreateCompatibilityFeedback(context.Context, auth.Principal, learning.CompatibilityFeedbackInput) (string, error)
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

type CampusReadinessExecutor interface {
	Check(context.Context) readiness.Report
}
type CampusReadiness struct{ executor CampusReadinessExecutor }

func NewCampusReadiness(executor CampusReadinessExecutor) *CampusReadiness {
	return &CampusReadiness{executor: executor}
}
func (h *CampusReadiness) Handle(c *gin.Context) {
	if h.executor == nil {
		c.JSON(http.StatusServiceUnavailable, readiness.Report{Ready: false})
		return
	}
	report := h.executor.Check(c.Request.Context())
	status := http.StatusOK
	if !report.Ready {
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
	default:
		compat.Error(c, http.StatusInternalServerError, "internal error")
	}
}
