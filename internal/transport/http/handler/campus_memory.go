package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

type CampusMemoryExecutor interface {
	Query(context.Context, auth.Principal, memory.Query) ([]memory.Candidate, error)
	PutUserMemory(context.Context, auth.Principal, memory.Record) error
	DeleteUserMemory(context.Context, auth.Principal, string) error
}

type CampusMemory struct{ service CampusMemoryExecutor }

func NewCampusMemory(service CampusMemoryExecutor) *CampusMemory {
	return &CampusMemory{service: service}
}

type campusUserMemory struct {
	ID         string    `json:"_id"`
	Key        string    `json:"key"`
	Value      string    `json:"value"`
	Category   string    `json:"category"`
	SourceType string    `json:"source_type"`
	Revision   int       `json:"revision"`
	CreatedAt  time.Time `json:"created_at"`
}

func (h *CampusMemory) List(c *gin.Context) {
	p, ok := campusPrincipal(c)
	if !ok {
		return
	}
	values, err := h.service.Query(c.Request.Context(), p, memory.Query{AsOf: time.Now().UTC(), UserLimit: 100})
	if err != nil {
		memoryError(c, err)
		return
	}
	result := make([]campusUserMemory, 0)
	for _, value := range values {
		if value.Type != memory.TypeUser {
			continue
		}
		result = append(result, campusUserMemory{ID: value.ID, Key: first(value.Keys), Value: value.Content,
			Category: value.Metadata["category"], SourceType: string(value.Provenance.Type), Revision: 1, CreatedAt: value.CreatedAt})
	}
	compat.Success(c, http.StatusOK, result)
}

func (h *CampusMemory) Put(c *gin.Context) {
	p, ok := campusPrincipal(c)
	if !ok {
		return
	}
	var request struct {
		Key      string `json:"key"`
		Value    any    `json:"value"`
		Category string `json:"category"`
		Consent  bool   `json:"consent"`
	}
	if err := c.ShouldBindJSON(&request); err != nil || !request.Consent || strings.TrimSpace(request.Key) == "" {
		compat.Error(c, http.StatusBadRequest, "explicit consent, key, and value are required")
		return
	}
	now := time.Now().UTC()
	value := memory.Record{UserID: p.UserID, Key: strings.TrimSpace(request.Key), Content: strings.TrimSpace(fmt.Sprint(request.Value)),
		Provenance: memory.Provenance{Type: memory.ProvenanceExplicitUser, ActorID: p.UserID}, Importance: .5,
		Metadata: map[string]string{"category": strings.TrimSpace(request.Category)}, CreatedAt: now, UpdatedAt: now}
	if err := h.service.PutUserMemory(c.Request.Context(), p, value); err != nil {
		memoryError(c, err)
		return
	}
	values, err := h.service.Query(c.Request.Context(), p, memory.Query{AsOf: now, UserLimit: 100})
	if err != nil {
		memoryError(c, err)
		return
	}
	for _, item := range values {
		if item.Type == memory.TypeUser && first(item.Keys) == value.Key {
			compat.Success(c, http.StatusOK, campusUserMemory{ID: item.ID, Key: value.Key, Value: item.Content, Category: item.Metadata["category"], SourceType: string(item.Provenance.Type), Revision: 1, CreatedAt: item.CreatedAt})
			return
		}
	}
	compat.Error(c, http.StatusInternalServerError, "memory persistence could not be verified")
}

func (h *CampusMemory) Delete(c *gin.Context) {
	p, ok := campusPrincipal(c)
	if !ok {
		return
	}
	if err := h.service.DeleteUserMemory(c.Request.Context(), p, c.Param("id")); err != nil {
		memoryError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, map[string]string{"deleted": c.Param("id")})
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func memoryError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, memory.ErrForbidden):
		compat.Error(c, http.StatusForbidden, "forbidden")
	case errors.Is(err, memory.ErrNotFound):
		compat.Error(c, http.StatusNotFound, "not found")
	case errors.Is(err, memory.ErrInvalidArgument):
		compat.Error(c, http.StatusBadRequest, "invalid memory")
	default:
		compat.Error(c, http.StatusServiceUnavailable, "memory unavailable")
	}
}
