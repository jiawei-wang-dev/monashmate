package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	campusauth "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

type PrincipalResolver interface {
	ResolvePrincipal(context.Context, string) (campusauth.Principal, error)
}

func CampusAuthentication(logger *slog.Logger, resolver PrincipalResolver) gin.HandlerFunc {
	return func(c *gin.Context) {
		if resolver == nil {
			logger.Error("campus authentication unavailable", "request_id", c.GetString("request_id"))
			compat.Error(c, http.StatusInternalServerError, "authentication unavailable")
			return
		}
		token, err := bearerToken(c.GetHeader("Authorization"))
		if err != nil {
			logAuthFailure(logger, c, err)
			compat.DomainError(c, err)
			return
		}
		principal, err := resolver.ResolvePrincipal(c.Request.Context(), token)
		if err != nil {
			logAuthFailure(logger, c, err)
			compat.DomainError(c, err)
			return
		}
		c.Request = c.Request.WithContext(campusauth.ContextWithPrincipal(c.Request.Context(), principal))
		logger.Info(
			"campus authentication succeeded",
			"request_id", c.GetString("request_id"),
			"user_id", principal.UserID,
		)
		c.Next()
	}
}

func RequireRoles(roles ...campusauth.Role) gin.HandlerFunc {
	allowed := make(map[campusauth.Role]struct{}, len(roles))
	for _, role := range roles {
		allowed[role] = struct{}{}
	}
	return func(c *gin.Context) {
		principal, err := campusauth.PrincipalFromContext(c.Request.Context())
		if err != nil {
			compat.DomainError(c, err)
			return
		}
		if _, ok := allowed[principal.Role]; !ok {
			compat.DomainError(c, campusauth.ErrForbidden)
			return
		}
		c.Next()
	}
}

func bearerToken(authorization string) (string, error) {
	if strings.TrimSpace(authorization) == "" {
		return "", campusauth.ErrMissingToken
	}
	parts := strings.Fields(authorization)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", campusauth.ErrMalformedToken
	}
	return parts[1], nil
}

func logAuthFailure(logger *slog.Logger, c *gin.Context, err error) {
	category := "invalid_token"
	switch {
	case errors.Is(err, campusauth.ErrMissingToken):
		category = "missing_token"
	case errors.Is(err, campusauth.ErrMalformedToken):
		category = "malformed_token"
	case errors.Is(err, campusauth.ErrTokenExpired):
		category = "expired_token"
	case errors.Is(err, campusauth.ErrUserDisabled):
		category = "user_disabled"
	case errors.Is(err, campusauth.ErrNotFound):
		category = "user_not_found"
	case errors.Is(err, campusauth.ErrUnavailable):
		category = "auth_unavailable"
	}
	logger.Warn(
		"campus authentication failed",
		"request_id", c.GetString("request_id"),
		"category", category,
	)
}
