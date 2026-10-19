package auth

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

var (
	ErrInvalidArgument     = errors.New("invalid campus auth argument")
	ErrInvalidConfig       = errors.New("invalid campus auth configuration")
	ErrNotFound            = errors.New("campus user not found")
	ErrUnavailable         = errors.New("campus auth store unavailable")
	ErrConflict            = errors.New("campus auth conflict")
	ErrInvalidCredentials  = errors.New("invalid credentials")
	ErrUserDisabled        = errors.New("campus user is disabled")
	ErrMissingToken        = errors.New("authentication token is missing")
	ErrMalformedToken      = errors.New("authentication token is malformed")
	ErrInvalidSignature    = errors.New("authentication token signature is invalid")
	ErrTokenExpired        = errors.New("authentication token is expired")
	ErrTokenSubjectMissing = errors.New("authentication token subject is missing")
	ErrPrincipalMissing    = errors.New("authenticated principal is missing")
	ErrForbidden           = errors.New("campus action is forbidden")
)

type Role string

const (
	RoleStudent         Role = "student"
	RoleDepartmentAdmin Role = "department_admin"
	RoleSystemAdmin     Role = "system_admin"
)

func (r Role) Valid() bool {
	return r == RoleStudent || r == RoleDepartmentAdmin || r == RoleSystemAdmin
}

type UserStatus string

const (
	UserActive   UserStatus = "active"
	UserDisabled UserStatus = "disabled"
)

func (s UserStatus) Valid() bool {
	return s == UserActive || s == UserDisabled
}

type User struct {
	ID           string
	Username     string
	DisplayName  string
	PasswordHash string
	Role         Role
	Status       UserStatus
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (u User) Validate() error {
	if strings.TrimSpace(u.ID) == "" || len(u.ID) > 64 {
		return fmt.Errorf("%w: user ID is required and must not exceed 64 bytes", ErrInvalidArgument)
	}
	if strings.TrimSpace(u.Username) == "" || len(u.Username) > 128 {
		return fmt.Errorf("%w: username is required and must not exceed 128 bytes", ErrInvalidArgument)
	}
	if strings.TrimSpace(u.DisplayName) == "" || len(u.DisplayName) > 255 {
		return fmt.Errorf("%w: display name is required and must not exceed 255 bytes", ErrInvalidArgument)
	}
	if strings.TrimSpace(u.PasswordHash) == "" {
		return fmt.Errorf("%w: password hash is required", ErrInvalidArgument)
	}
	if !u.Role.Valid() {
		return fmt.Errorf("%w: unsupported role %q", ErrInvalidArgument, u.Role)
	}
	if !u.Status.Valid() {
		return fmt.Errorf("%w: unsupported user status %q", ErrInvalidArgument, u.Status)
	}
	if u.CreatedAt.IsZero() || u.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: user timestamps are required", ErrInvalidArgument)
	}
	return nil
}

type DepartmentScope struct {
	Global      bool
	Departments []fact.DepartmentID
}

func NewDepartmentScope(global bool, departments []fact.DepartmentID) DepartmentScope {
	if global {
		return DepartmentScope{Global: true}
	}
	return DepartmentScope{Departments: normalizeDepartments(departments)}
}

func (s DepartmentScope) Contains(departmentID fact.DepartmentID) bool {
	if s.Global {
		return true
	}
	for _, permitted := range s.Departments {
		if permitted == departmentID {
			return true
		}
	}
	return false
}

type Principal struct {
	UserID          string
	Username        string
	DisplayName     string
	Role            Role
	DepartmentScope DepartmentScope
	IsSystemAdmin   bool
}

type principalContextKey struct{}

func ContextWithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, principal)
}

func PrincipalFromContext(ctx context.Context) (Principal, error) {
	principal, ok := ctx.Value(principalContextKey{}).(Principal)
	if !ok || strings.TrimSpace(principal.UserID) == "" {
		return Principal{}, ErrPrincipalMissing
	}
	return principal, nil
}

func normalizeDepartments(departments []fact.DepartmentID) []fact.DepartmentID {
	seen := make(map[fact.DepartmentID]struct{}, len(departments))
	result := make([]fact.DepartmentID, 0, len(departments))
	for _, departmentID := range departments {
		if strings.TrimSpace(string(departmentID)) == "" {
			continue
		}
		if _, exists := seen[departmentID]; exists {
			continue
		}
		seen[departmentID] = struct{}{}
		result = append(result, departmentID)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}
