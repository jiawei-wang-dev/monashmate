package compat

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	campusauth "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

func Success(c *gin.Context, status int, data any) {
	c.JSON(status, Envelope{Code: 0, Message: "ok", Data: data})
}

func Error(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, Envelope{Code: status, Message: message, Data: nil})
}

func DomainError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, campusauth.ErrInvalidArgument), errors.Is(err, fact.ErrInvalidArgument):
		Error(c, http.StatusBadRequest, "invalid request")
	case errors.Is(err, campusauth.ErrMissingToken),
		errors.Is(err, campusauth.ErrMalformedToken),
		errors.Is(err, campusauth.ErrInvalidSignature),
		errors.Is(err, campusauth.ErrTokenExpired),
		errors.Is(err, campusauth.ErrTokenSubjectMissing),
		errors.Is(err, campusauth.ErrInvalidCredentials),
		errors.Is(err, campusauth.ErrNotFound),
		errors.Is(err, campusauth.ErrUserDisabled),
		errors.Is(err, campusauth.ErrPrincipalMissing):
		Error(c, http.StatusUnauthorized, "unauthorized")
	case errors.Is(err, campusauth.ErrForbidden):
		Error(c, http.StatusForbidden, "forbidden")
	case errors.Is(err, fact.ErrNotFound):
		Error(c, http.StatusNotFound, "not found")
	case errors.Is(err, campusauth.ErrConflict), errors.Is(err, fact.ErrConflict):
		Error(c, http.StatusConflict, "conflict")
	default:
		Error(c, http.StatusInternalServerError, "internal error")
	}
}
