package handler

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	campusauth "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/transport/http/compat"
)

type CampusAuthExecutor interface {
	Login(context.Context, string, string) (campusauth.LoginResult, error)
}

type DepartmentExecutor interface {
	ListDepartments(context.Context) ([]fact.Department, error)
	CreateDepartment(context.Context, fact.Department) error
}

type Campus struct {
	auth        CampusAuthExecutor
	departments DepartmentExecutor
	now         func() time.Time
}

func NewCampus(authExecutor CampusAuthExecutor, departments DepartmentExecutor) *Campus {
	return &Campus{auth: authExecutor, departments: departments, now: time.Now}
}

type loginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type compatibilityUser struct {
	ID            string              `json:"id"`
	Username      string              `json:"username"`
	Name          string              `json:"name"`
	Role          string              `json:"role"`
	DeptID        string              `json:"dept_id"`
	CampusRole    campusauth.Role     `json:"campus_role"`
	DepartmentIDs []fact.DepartmentID `json:"department_ids"`
	GlobalScope   bool                `json:"global_scope"`
}

type loginResponse struct {
	Token string            `json:"token"`
	User  compatibilityUser `json:"user"`
}

func (h *Campus) Login(c *gin.Context) {
	if h.auth == nil {
		compat.Error(c, http.StatusInternalServerError, "authentication unavailable")
		return
	}
	var request loginRequest
	if err := c.ShouldBindJSON(&request); err != nil || strings.TrimSpace(request.Username) == "" || request.Password == "" {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	result, err := h.auth.Login(c.Request.Context(), request.Username, request.Password)
	if err != nil {
		if errors.Is(err, campusauth.ErrInvalidCredentials) || errors.Is(err, campusauth.ErrUserDisabled) {
			compat.Error(c, http.StatusUnauthorized, "invalid credentials")
			return
		}
		compat.DomainError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, loginResponse{Token: result.Token, User: compatibilityUserFromPrincipal(result.Principal)})
}

func (h *Campus) Me(c *gin.Context) {
	principal, err := campusauth.PrincipalFromContext(c.Request.Context())
	if err != nil {
		compat.DomainError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, compatibilityUserFromPrincipal(principal))
}

type compatibilityDepartment struct {
	ID         string   `json:"_id"`
	Name       string   `json:"name"`
	NameEN     string   `json:"name_en,omitempty"`
	ServiceKey string   `json:"service_key,omitempty"`
	Category   string   `json:"category,omitempty"`
	AdminUsers []string `json:"admin_users,omitempty"`
}

type createDepartmentRequest struct {
	ID         string   `json:"id" binding:"required"`
	Name       string   `json:"name" binding:"required"`
	NameEN     string   `json:"name_en"`
	Category   string   `json:"category"`
	AdminUsers []string `json:"admin_users"`
}

var departmentIDPattern = regexp.MustCompile(`^dept_[a-z0-9][a-z0-9_-]*$`)

func (h *Campus) ListDepartments(c *gin.Context) {
	if h.departments == nil {
		compat.Error(c, http.StatusInternalServerError, "department service unavailable")
		return
	}
	departments, err := h.departments.ListDepartments(c.Request.Context())
	if err != nil {
		compat.DomainError(c, err)
		return
	}
	sortDepartmentsForCompatibility(departments)
	response := make([]compatibilityDepartment, 0, len(departments))
	for _, department := range departments {
		response = append(response, compatibilityDepartment{
			ID: string(department.ID), Name: department.Name,
			ServiceKey: fact.DepartmentServiceKey(department.ID),
			NameEN:     compatibilityDepartmentEnglishNames[department.ID], Category: department.Category,
		})
	}
	compat.Success(c, http.StatusOK, response)
}

func (h *Campus) CreateDepartment(c *gin.Context) {
	principal, err := campusauth.PrincipalFromContext(c.Request.Context())
	if err != nil {
		compat.DomainError(c, err)
		return
	}
	if !campusauth.HasPermission(principal, campusauth.PermissionCreateDepartment) {
		compat.DomainError(c, campusauth.ErrForbidden)
		return
	}
	if h.departments == nil {
		compat.Error(c, http.StatusInternalServerError, "department service unavailable")
		return
	}
	var request createDepartmentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	request.ID = strings.TrimSpace(request.ID)
	request.Name = strings.TrimSpace(request.Name)
	request.NameEN = strings.TrimSpace(request.NameEN)
	request.Category = strings.TrimSpace(request.Category)
	if !departmentIDPattern.MatchString(request.ID) || len(request.ID) > 64 || request.Name == "" {
		compat.Error(c, http.StatusBadRequest, "invalid request")
		return
	}
	if request.Category == "" {
		request.Category = "general"
	}
	now := h.now().UTC()
	department := fact.Department{
		ID: fact.DepartmentID(request.ID), Name: request.Name, Category: request.Category,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := h.departments.CreateDepartment(c.Request.Context(), department); err != nil {
		compat.DomainError(c, err)
		return
	}
	compat.Success(c, http.StatusOK, compatibilityDepartment{
		ID: request.ID, Name: request.Name, NameEN: request.NameEN,
		Category: request.Category, AdminUsers: request.AdminUsers,
	})
}

func compatibilityUserFromPrincipal(principal campusauth.Principal) compatibilityUser {
	role := "student"
	if principal.Role == campusauth.RoleDepartmentAdmin || principal.Role == campusauth.RoleSystemAdmin {
		role = "admin"
	}
	departmentID := ""
	if principal.Role == campusauth.RoleDepartmentAdmin && len(principal.DepartmentScope.Departments) > 0 {
		departmentID = string(principal.DepartmentScope.Departments[0])
	}
	return compatibilityUser{
		ID: principal.UserID, Username: principal.Username, Name: principal.DisplayName,
		Role: role, DeptID: departmentID, CampusRole: principal.Role,
		DepartmentIDs: append([]fact.DepartmentID{}, principal.DepartmentScope.Departments...), GlobalScope: principal.DepartmentScope.Global,
	}
}

var compatibilityDepartmentEnglishNames = map[fact.DepartmentID]string{
	fact.DepartmentJWC:  "Academic Affairs",
	fact.DepartmentXSC:  "Student Affairs",
	fact.DepartmentCWC:  "Finance",
	fact.DepartmentRSC:  "Human Resources",
	fact.DepartmentYJSY: "Graduate School",
	fact.DepartmentZFXY: "Monash Abroad",
	fact.DepartmentHQAQ: "Logistics & Security",
}

func sortDepartmentsForCompatibility(departments []fact.Department) {
	order := make(map[fact.DepartmentID]int, len(fact.FrozenDepartments()))
	for index, department := range fact.FrozenDepartments() {
		order[department.ID] = index
	}
	sort.SliceStable(departments, func(i, j int) bool {
		left, leftKnown := order[departments[i].ID]
		right, rightKnown := order[departments[j].ID]
		if leftKnown && rightKnown {
			return left < right
		}
		if leftKnown != rightKnown {
			return leftKnown
		}
		return departments[i].ID < departments[j].ID
	})
}
