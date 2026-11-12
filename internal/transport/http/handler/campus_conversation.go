package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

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
