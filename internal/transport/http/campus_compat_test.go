package httptransport

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	campusauth "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

const compatibilityTestSecret = "phase-2-http-test-secret-at-least-32-bytes"

func TestCampusCompatibilityLoginAndMeMatchFixtures(t *testing.T) {
	router, authService, store, _ := newCampusCompatibilityRouter(t)

	loginRequest := readFixtureBytes(t, "auth_login_request.json")
	loginRecorder := performJSONRequest(router, http.MethodPost, "/api/v1/auth/login", loginRequest, "")
	if loginRecorder.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", loginRecorder.Code, loginRecorder.Body.String())
	}
	var loginBody struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Token string         `json:"token"`
			User  map[string]any `json:"user"`
		} `json:"data"`
	}
	decodeRecorderJSON(t, loginRecorder, &loginBody)
	var loginFixture struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			User map[string]any `json:"user"`
		} `json:"data"`
	}
	readMigrationJSON(t, fixturePath(t, "auth_login_response.json"), &loginFixture)
	loginFixture.Data.User["campus_role"] = "student"
	loginFixture.Data.User["department_ids"] = []any{}
	loginFixture.Data.User["global_scope"] = true
	if loginBody.Code != loginFixture.Code || loginBody.Message != loginFixture.Message ||
		!reflect.DeepEqual(loginBody.Data.User, loginFixture.Data.User) || loginBody.Data.Token == "" {
		t.Fatalf("login response = %#v, fixture = %#v", loginBody, loginFixture)
	}

	adminLogin, err := authService.Login(context.Background(), "admin", "admin123")
	if err != nil {
		t.Fatalf("admin Login() error = %v", err)
	}
	meRecorder := performJSONRequest(router, http.MethodGet, "/api/v1/auth/me", nil, adminLogin.Token)
	if meRecorder.Code != http.StatusOK {
		t.Fatalf("me status = %d, body = %s", meRecorder.Code, meRecorder.Body.String())
	}
	var meActual, meExpected map[string]any
	decodeRecorderJSON(t, meRecorder, &meActual)
	readMigrationJSON(t, fixturePath(t, "auth_me_response.json"), &meExpected)
	expectedUser := meExpected["data"].(map[string]any)
	expectedUser["campus_role"] = "system_admin"
	expectedUser["department_ids"] = []any{}
	expectedUser["global_scope"] = true
	if !reflect.DeepEqual(meActual, meExpected) {
		t.Fatalf("me response = %#v, fixture = %#v", meActual, meExpected)
	}

	store.setStatus("admin", campusauth.UserDisabled)
	disabledRecorder := performJSONRequest(router, http.MethodGet, "/api/v1/auth/me", nil, adminLogin.Token)
	assertCompatibilityError(t, disabledRecorder, http.StatusUnauthorized)
}

func TestCampusCompatibilityDepartmentsMatchFixturesAndEnforceSystemAdmin(t *testing.T) {
	router, authService, _, departments := newCampusCompatibilityRouter(t)
	studentLogin, err := authService.Login(context.Background(), "student", "student123")
	if err != nil {
		t.Fatal(err)
	}
	listRecorder := performJSONRequest(router, http.MethodGet, "/api/v1/departments", nil, studentLogin.Token)
	if listRecorder.Code != http.StatusOK {
		t.Fatalf("list departments status = %d, body = %s", listRecorder.Code, listRecorder.Body.String())
	}
	var listActual, listExpected map[string]any
	decodeRecorderJSON(t, listRecorder, &listActual)
	readMigrationJSON(t, fixturePath(t, "departments_response.json"), &listExpected)
	if !reflect.DeepEqual(listActual, listExpected) {
		t.Fatalf("departments response = %#v, fixture = %#v", listActual, listExpected)
	}

	createRequest := readFixtureBytes(t, "department_create_request.json")
	studentCreate := performJSONRequest(router, http.MethodPost, "/api/v1/departments", createRequest, studentLogin.Token)
	assertCompatibilityError(t, studentCreate, http.StatusForbidden)
	departmentAdminLogin, err := authService.Login(context.Background(), "jwc_admin", "admin123")
	if err != nil {
		t.Fatal(err)
	}
	departmentAdminCreate := performJSONRequest(router, http.MethodPost, "/api/v1/departments", createRequest, departmentAdminLogin.Token)
	assertCompatibilityError(t, departmentAdminCreate, http.StatusForbidden)

	systemAdminLogin, err := authService.Login(context.Background(), "admin", "admin123")
	if err != nil {
		t.Fatal(err)
	}
	createRecorder := performJSONRequest(router, http.MethodPost, "/api/v1/departments", createRequest, systemAdminLogin.Token)
	if createRecorder.Code != http.StatusOK {
		t.Fatalf("create department status = %d, body = %s", createRecorder.Code, createRecorder.Body.String())
	}
	var createActual, createExpected map[string]any
	decodeRecorderJSON(t, createRecorder, &createActual)
	readMigrationJSON(t, fixturePath(t, "department_create_response.json"), &createExpected)
	if !reflect.DeepEqual(createActual, createExpected) {
		t.Fatalf("create response = %#v, fixture = %#v", createActual, createExpected)
	}
	if departments.created.ID != "dept_example" {
		t.Fatalf("created department = %#v", departments.created)
	}
}

func TestCampusAuthenticationRejectsMissingMalformedAndTamperedTokens(t *testing.T) {
	router, authService, _, _ := newCampusCompatibilityRouter(t)
	missing := performJSONRequest(router, http.MethodGet, "/api/v1/auth/me", nil, "")
	assertCompatibilityError(t, missing, http.StatusUnauthorized)

	malformedRequest := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	malformedRequest.Header.Set("Authorization", "Basic credentials")
	malformedRecorder := httptest.NewRecorder()
	router.ServeHTTP(malformedRecorder, malformedRequest)
	assertCompatibilityError(t, malformedRecorder, http.StatusUnauthorized)

	login, err := authService.Login(context.Background(), "student", "student123")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(login.Token, ".")
	if len(parts) != 3 {
		t.Fatalf("token parts = %d, want 3", len(parts))
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) == 0 {
		t.Fatalf("decode token signature: %v", err)
	}
	signature[0] ^= 0xff
	parts[2] = base64.RawURLEncoding.EncodeToString(signature)
	tampered := strings.Join(parts, ".")
	tamperedRecorder := performJSONRequest(router, http.MethodGet, "/api/v1/auth/me", nil, tampered)
	assertCompatibilityError(t, tamperedRecorder, http.StatusUnauthorized)
}

func TestCampusLoginDoesNotRevealWhetherUsernameOrPasswordWasWrong(t *testing.T) {
	router, _, _, _ := newCampusCompatibilityRouter(t)
	unknown := performJSONRequest(
		router,
		http.MethodPost,
		"/api/v1/auth/login",
		[]byte(`{"username":"missing","password":"student123"}`),
		"",
	)
	wrongPassword := performJSONRequest(
		router,
		http.MethodPost,
		"/api/v1/auth/login",
		[]byte(`{"username":"student","password":"wrong-password"}`),
		"",
	)
	if unknown.Code != http.StatusUnauthorized || wrongPassword.Code != http.StatusUnauthorized || unknown.Body.String() != wrongPassword.Body.String() {
		t.Fatalf("login errors differ: unknown=%d %s wrong=%d %s", unknown.Code, unknown.Body.String(), wrongPassword.Code, wrongPassword.Body.String())
	}
}

func TestCampusMeReflectsRevokedScopeFromCurrentStore(t *testing.T) {
	router, authService, store, _ := newCampusCompatibilityRouter(t)
	login, err := authService.Login(context.Background(), "jwc_admin", "admin123")
	if err != nil {
		t.Fatal(err)
	}
	store.setScopes("jwc_admin", nil)
	recorder := performJSONRequest(router, http.MethodGet, "/api/v1/auth/me", nil, login.Token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("me status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var body struct {
		Data struct {
			DeptID string `json:"dept_id"`
		} `json:"data"`
	}
	decodeRecorderJSON(t, recorder, &body)
	if body.Data.DeptID != "" {
		t.Fatalf("dept_id = %q, want revoked scope to disappear", body.Data.DeptID)
	}
	principal, err := authService.ResolvePrincipal(context.Background(), login.Token)
	if err != nil {
		t.Fatal(err)
	}
	if campusauth.CanAccessDepartment(principal, fact.DepartmentJWC) {
		t.Fatal("old token retained revoked department access")
	}
}

func newCampusCompatibilityRouter(t *testing.T) (*gin.Engine, *campusauth.Service, *compatibilityAuthStore, *compatibilityDepartmentStore) {
	t.Helper()
	hashStudent, err := campusauth.HashPassword("student123")
	if err != nil {
		t.Fatal(err)
	}
	hashAdmin, err := campusauth.HashPassword("admin123")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 20, 10, 0, 0, 0, time.UTC)
	store := &compatibilityAuthStore{
		users: map[string]campusauth.User{
			"student":   {ID: "student", Username: "student", DisplayName: "Student", PasswordHash: hashStudent, Role: campusauth.RoleStudent, Status: campusauth.UserActive, CreatedAt: now, UpdatedAt: now},
			"admin":     {ID: "admin", Username: "admin", DisplayName: "Administrator", PasswordHash: hashAdmin, Role: campusauth.RoleSystemAdmin, Status: campusauth.UserActive, CreatedAt: now, UpdatedAt: now},
			"jwc_admin": {ID: "jwc_admin", Username: "jwc_admin", DisplayName: "JWC Admin", PasswordHash: hashAdmin, Role: campusauth.RoleDepartmentAdmin, Status: campusauth.UserActive, CreatedAt: now, UpdatedAt: now},
		},
		scopes: map[string][]fact.DepartmentID{"jwc_admin": {fact.DepartmentJWC}},
	}
	tokens, err := campusauth.NewTokenManager(compatibilityTestSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	authService, err := campusauth.NewService(store, tokens)
	if err != nil {
		t.Fatal(err)
	}
	departmentStore := &compatibilityDepartmentStore{departments: fact.FrozenDepartments()}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	gin.SetMode(gin.TestMode)
	router := NewRouter(logger, "watchops-lite", RouterDependencies{CampusAuth: authService, Departments: departmentStore})
	return router, authService, store, departmentStore
}

type compatibilityAuthStore struct {
	mu     sync.RWMutex
	users  map[string]campusauth.User
	scopes map[string][]fact.DepartmentID
}

func (s *compatibilityAuthStore) FindUserByUsername(_ context.Context, username string) (campusauth.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	user, ok := s.users[username]
	if !ok {
		return campusauth.User{}, campusauth.ErrNotFound
	}
	return user, nil
}

func (s *compatibilityAuthStore) GetUser(_ context.Context, id string) (campusauth.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, user := range s.users {
		if user.ID == id {
			return user, nil
		}
	}
	return campusauth.User{}, campusauth.ErrNotFound
}

func (s *compatibilityAuthStore) ListDepartmentScopes(_ context.Context, userID string) ([]fact.DepartmentID, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]fact.DepartmentID(nil), s.scopes[userID]...), nil
}

func (s *compatibilityAuthStore) setStatus(username string, status campusauth.UserStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user := s.users[username]
	user.Status = status
	s.users[username] = user
}

func (s *compatibilityAuthStore) setScopes(username string, scopes []fact.DepartmentID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scopes[username] = append([]fact.DepartmentID(nil), scopes...)
}

type compatibilityDepartmentStore struct {
	mu          sync.Mutex
	departments []fact.Department
	created     fact.Department
}

func (s *compatibilityDepartmentStore) ListDepartments(context.Context) ([]fact.Department, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]fact.Department(nil), s.departments...), nil
}

func (s *compatibilityDepartmentStore) CreateDepartment(_ context.Context, department fact.Department) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.departments {
		if existing.ID == department.ID {
			return fact.ErrConflict
		}
	}
	s.created = department
	s.departments = append(s.departments, department)
	return nil
}

func performJSONRequest(router http.Handler, method, path string, body []byte, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func decodeRecorderJSON(t *testing.T, recorder *httptest.ResponseRecorder, destination any) {
	t.Helper()
	if err := json.NewDecoder(recorder.Body).Decode(destination); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}

func assertCompatibilityError(t *testing.T, recorder *httptest.ResponseRecorder, status int) {
	t.Helper()
	if recorder.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", recorder.Code, status, recorder.Body.String())
	}
	var envelope struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    any    `json:"data"`
	}
	decodeRecorderJSON(t, recorder, &envelope)
	if envelope.Code != status || envelope.Message == "" || envelope.Data != nil {
		t.Fatalf("error envelope = %#v", envelope)
	}
}

func fixturePath(t *testing.T, name string) string {
	t.Helper()
	return migrationFixtureRoot(t) + "/testdata/contracts/" + name
}

func readFixtureBytes(t *testing.T, name string) []byte {
	t.Helper()
	content, err := os.ReadFile(fixturePath(t, name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return content
}

var _ campusauth.Store = (*compatibilityAuthStore)(nil)
