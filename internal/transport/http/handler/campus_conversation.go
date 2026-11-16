package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/conversation"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

type CampusConversationExecutor interface {
	List(context.Context, string, int64) ([]conversation.Summary, error)
	History(context.Context, string, string) ([]json.RawMessage, error)
	Delete(context.Context, string, string) error
}

type CampusConversation struct{ service CampusConversationExecutor }

func NewCampusConversation(service CampusConversationExecutor) *CampusConversation {
	return &CampusConversation{service: service}
}

func (h *CampusConversation) List(c *gin.Context) {
	p, ok := campusPrincipal(c)
	if !ok {
		return
	}
	values, err := h.service.List(c.Request.Context(), p.UserID, 50)
	if err != nil {
		compat.Error(c, http.StatusServiceUnavailable, "conversation history unavailable")
		return
	}
	compat.Success(c, http.StatusOK, values)
}

func (h *CampusConversation) History(c *gin.Context) {
	p, ok := campusPrincipal(c)
	if !ok {
		return
	}
	values, err := h.service.History(c.Request.Context(), p.UserID, c.Param("session_id"))
	if errors.Is(err, conversation.ErrNotFound) {
		compat.Error(c, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		compat.Error(c, http.StatusServiceUnavailable, "conversation history unavailable")
		return
	}
	compat.Success(c, http.StatusOK, values)
}

func (h *CampusConversation) Delete(c *gin.Context) {
	p, ok := campusPrincipal(c)
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), p.UserID, c.Param("session_id")); err != nil {
		compat.Error(c, http.StatusServiceUnavailable, "conversation history unavailable")
		return
	}
	compat.Success(c, http.StatusOK, map[string]string{"cleared": c.Param("session_id")})
}

func (h *CampusConversation) Messages(c *gin.Context) {
	principal, ok := campusPrincipal(c)
	if !ok {
		return
	}
	service, ok := h.service.(interface {
		HistoryPage(context.Context, string, string, int64, int) (conversation.HistoryPage, error)
	})
	if !ok {
		compat.Error(c, http.StatusServiceUnavailable, "history pagination unavailable")
		return
	}
	before, err := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
	if err != nil || before < 0 {
		compat.Error(c, http.StatusBadRequest, "invalid history cursor")
		return
	}
	page, err := service.HistoryPage(c.Request.Context(), principal.UserID, c.Param("session_id"), before, 100)
	if errors.Is(err, conversation.ErrNotFound) {
		compat.Error(c, http.StatusNotFound, "conversation expired or not found")
		return
	}
	if err != nil {
		compat.Error(c, http.StatusServiceUnavailable, "history unavailable")
		return
	}
	compat.Success(c, http.StatusOK, page)
}
