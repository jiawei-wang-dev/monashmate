package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/portal"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

type CampusPortalExecutor interface {
	Dashboard(context.Context, auth.Principal) (map[string]any, error)
	Agents(context.Context, auth.Principal) ([]map[string]any, error)
	Insights(context.Context, auth.Principal) (map[string]any, error)
	HITLEvidence(context.Context, auth.Principal, string, string) (map[string]any, error)
	HITLTrace(context.Context, auth.Principal, string) (map[string]any, error)
}

func (h *CampusPortal) LoopAction(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	service, ok := h.service.(interface {
		Workbench(context.Context, auth.Principal, portal.WorkbenchAction) (any, error)
	})
	if !ok {
		compat.Error(c, http.StatusServiceUnavailable, "learning workspace unavailable")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	var input portal.WorkbenchAction
	if err := c.ShouldBindJSON(&input); err != nil {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	result, err := service.Workbench(c.Request.Context(), principal, input)
	if err != nil {
		if input.Action == "release_regression" && errors.Is(err, learning.ErrInvalidArgument) {
			compat.Error(c, http.StatusBadRequest, "The candidate is not runnable or the complete release suite is not installed.")
			return
		}
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, result)
}

type campusLoopExecutor interface {
	FeedbackDetail(context.Context, auth.Principal, string) (map[string]any, error)
	ReplayFromFeedback(context.Context, auth.Principal, string) (learning.ReplayCase, error)
	CandidateRegression(context.Context, auth.Principal, string) (map[string]any, error)
}

func (h *CampusPortal) LoopCandidate(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	service, ok := h.service.(campusLoopExecutor)
	if !ok {
		compat.Error(c, http.StatusServiceUnavailable, "learning workspace unavailable")
		return
	}
	result, err := service.CandidateRegression(c.Request.Context(), principal, c.Param("id"))
	if err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, result)
}

func (h *CampusPortal) LoopFeedback(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	service, ok := h.service.(campusLoopExecutor)
	if !ok {
		compat.Error(c, http.StatusServiceUnavailable, "learning workspace unavailable")
		return
	}
	if c.Request.Method == http.MethodPost {
		result, err := service.ReplayFromFeedback(c.Request.Context(), principal, c.Param("id"))
		if err != nil {
			campusLearningError(c, err)
			return
		}
		compat.Success(c, http.StatusCreated, result)
		return
	}
	result, err := service.FeedbackDetail(c.Request.Context(), principal, c.Param("id"))
	if err != nil {
		campusLearningError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, result)
}

func (h *CampusPortal) HITLTrace(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	value, err := h.service.HITLTrace(c.Request.Context(), principal, c.Param("id"))
	if errors.Is(err, sql.ErrNoRows) {
		compat.Error(c, http.StatusNotFound, "case not found")
		return
	}
	h.respond(c, value, err)
}

func (h *CampusPortal) HITLEvidence(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	value, err := h.service.HITLEvidence(c.Request.Context(), principal, c.Param("id"), c.Param("evidence_id"))
	if errors.Is(err, sql.ErrNoRows) {
		compat.Error(c, http.StatusNotFound, "evidence not available for this case")
		return
	}
	h.respond(c, value, err)
}

type CampusPortal struct{ service CampusPortalExecutor }

func NewCampusPortal(service CampusPortalExecutor) *CampusPortal {
	return &CampusPortal{service: service}
}
func (h *CampusPortal) Dashboard(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	value, err := h.service.Dashboard(c.Request.Context(), principal)
	h.respond(c, value, err)
}
func (h *CampusPortal) Agents(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	value, err := h.service.Agents(c.Request.Context(), principal)
	h.respond(c, value, err)
}
func (h *CampusPortal) Insights(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	value, err := h.service.Insights(c.Request.Context(), principal)
	h.respond(c, value, err)
}
func (h *CampusPortal) respond(c *gin.Context, value any, err error) {
	if err != nil {
		if errors.Is(err, auth.ErrForbidden) {
			compat.Error(c, http.StatusForbidden, "forbidden")
			return
		}
		compat.Error(c, http.StatusServiceUnavailable, "admin data unavailable")
		return
	}
	compat.Success(c, http.StatusOK, value)
}
