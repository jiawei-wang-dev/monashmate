package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

const maxCampusChatBodyBytes = 64 << 10
const maxCampusQueryBytes = 16 << 10

type CampusChatExecutor interface {
	Run(context.Context, graph.Request) (graph.CampusFinalResult, error)
}

type CampusHITLRecorder interface {
	CreateFromResult(context.Context, auth.Principal, graph.CampusFinalResult) (learning.HITLCase, error)
}

type CampusConversationRecorder interface {
	Append(context.Context, string, string, string, any) error
}

type CampusChat struct {
	executor CampusChatExecutor
	hitl     CampusHITLRecorder
	history  CampusConversationRecorder
	now      func() time.Time
}

func NewCampusChat(executor CampusChatExecutor, hitl CampusHITLRecorder, history ...CampusConversationRecorder) *CampusChat {
	handler := &CampusChat{executor: executor, hitl: hitl, now: func() time.Time { return time.Now().UTC() }}
	if len(history) > 0 {
		handler.history = history[0]
	}
	return handler
}

func (h *CampusChat) Handle(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	if h.executor == nil {
		compat.Error(c, http.StatusServiceUnavailable, "campus chat unavailable")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxCampusChatBodyBytes)
	var request struct {
		Query     string   `json:"query" binding:"required"`
		SessionID string   `json:"session_id"`
		DeptIDs   []string `json:"dept_ids"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	request.Query, request.SessionID = strings.TrimSpace(request.Query), strings.TrimSpace(request.SessionID)
	if request.Query == "" || len(request.Query) > maxCampusQueryBytes || len(request.SessionID) > 128 || len(request.DeptIDs) > 16 {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	departments := make([]fact.DepartmentID, 0, len(request.DeptIDs))
	for _, raw := range request.DeptIDs {
		departmentID := fact.ResolveDepartmentKey(raw)
		if departmentID == "" || len(departmentID) > 64 {
			compat.Error(c, http.StatusBadRequest, "invalid request")
			return
		}
		if !principal.DepartmentScope.Contains(departmentID) {
			compat.Error(c, http.StatusForbidden, "forbidden")
			return
		}
		departments = append(departments, departmentID)
	}
	if request.SessionID == "" {
		request.SessionID = newTransportID("session_")
	}
	requestID := strings.TrimSpace(c.GetString("request_id"))
	if requestID == "" {
		requestID = newTransportID("request_")
	}
	result, err := h.executor.Run(c.Request.Context(), graph.Request{RequestID: requestID,
		SessionID: request.SessionID, Principal: principal, RawQuery: request.Query,
		StructuredInput: graph.StructuredInput{RequestedDepartments: departments}, AsOf: h.now(),
		ExecutionMode: graph.ExecutionModeOnline})
	if err != nil {
		if errors.Is(err, graph.ErrInvalidInput) {
			compat.Error(c, http.StatusBadRequest, "invalid request")
		} else if errors.Is(err, context.DeadlineExceeded) {
			compat.Error(c, http.StatusGatewayTimeout, "The request timed out. Please try again.")
		} else {
			compat.Error(c, http.StatusServiceUnavailable, "campus chat unavailable")
		}
		return
	}
	if result.Outcome == graph.OutcomeHITL {
		if h.hitl == nil {
			compat.Error(c, http.StatusServiceUnavailable, "human review unavailable")
			return
		}
		if _, err := h.hitl.CreateFromResult(c.Request.Context(), principal, result); err != nil {
			compat.Error(c, http.StatusServiceUnavailable, "human review unavailable")
			return
		}
		result.Answer = "This question has been referred for human review."
	}
	mapped := compat.MapCampusChatResult(result)
	if h.history != nil {
		if err := h.history.Append(c.Request.Context(), principal.UserID, request.SessionID, request.Query, mapped); err != nil {
			compat.Error(c, http.StatusServiceUnavailable, "conversation history unavailable")
			return
		}
	}
	compat.Success(c, http.StatusOK, mapped)
}

func newTransportID(prefix string) string {
	value := make([]byte, 12)
	if _, err := rand.Read(value); err != nil {
		return prefix + time.Now().UTC().Format("20060102150405.000000000")
	}
	return prefix + hex.EncodeToString(value)
}
