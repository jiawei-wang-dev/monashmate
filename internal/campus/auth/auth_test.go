package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

const testHMACSecret = "phase-2-test-secret-that-is-at-least-32-bytes"

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("student123")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if hash == "student123" || strings.Contains(hash, "student123") {
		t.Fatal("password hash contains the plaintext password")
	}
	if !VerifyPassword("student123", hash) {
		t.Fatal("VerifyPassword(correct) = false")
	}
	if VerifyPassword("wrong-password", hash) {
		t.Fatal("VerifyPassword(wrong) = true")
	}
	if VerifyPassword("student123", "not-a-password-hash") {
		t.Fatal("VerifyPassword(malformed hash) = true")
	}
}

func TestTokenManagerSignVerifyAndRejectsInvalidTokens(t *testing.T) {
	now := time.Date(2026, 10, 20, 10, 0, 0, 0, time.UTC)
	manager, err := NewTokenManager(testHMACSecret, time.Hour)
	if err != nil {
		t.Fatalf("NewTokenManager() error = %v", err)
	}
	manager.now = func() time.Time { return now }
	principal := Principal{
		UserID: "user_1", Role: RoleDepartmentAdmin,
		DepartmentScope: NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC}),
	}
	token, err := manager.Issue(principal)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	claims, err := manager.Verify(token)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if claims.Subject != principal.UserID || claims.Role != principal.Role || len(claims.Departments) != 1 {
		t.Fatalf("claims = %#v", claims)
	}

	parts := strings.Split(token, ".")
	tamperedPayload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var tamperedClaims TokenClaims
	if err := json.Unmarshal(tamperedPayload, &tamperedClaims); err != nil {
		t.Fatal(err)
	}
	tamperedClaims.Subject = "attacker"
	tamperedPayload, err = json.Marshal(tamperedClaims)
	if err != nil {
		t.Fatal(err)
	}
	tampered := "v1." + base64.RawURLEncoding.EncodeToString(tamperedPayload) + "." + parts[2]
	if _, err := manager.Verify(tampered); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("Verify(tampered) error = %v, want ErrInvalidSignature", err)
	}

	manager.now = func() time.Time { return now.Add(2 * time.Hour) }
	if _, err := manager.Verify(token); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("Verify(expired) error = %v, want ErrTokenExpired", err)
	}
}

func TestTokenManagerRejectsMissingSubjectAndInvalidConfiguration(t *testing.T) {
	if _, err := NewTokenManager("short", time.Hour); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewTokenManager(short secret) error = %v, want ErrInvalidConfig", err)
	}
	manager, err := NewTokenManager(testHMACSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Issue(Principal{}); !errors.Is(err, ErrTokenSubjectMissing) {
		t.Fatalf("Issue(missing subject) error = %v, want ErrTokenSubjectMissing", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	manager.now = func() time.Time { return now }
	claims := TokenClaims{IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix()}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	token := "v1." + encoded + "." + base64.RawURLEncoding.EncodeToString(manager.sign(encoded))
	if _, err := manager.Verify(token); !errors.Is(err, ErrTokenSubjectMissing) {
		t.Fatalf("Verify(missing subject) error = %v, want ErrTokenSubjectMissing", err)
	}
	if _, err := manager.Verify("v1.***.***"); !errors.Is(err, ErrMalformedToken) {
		t.Fatalf("Verify(malformed) error = %v, want ErrMalformedToken", err)
	}
}

func TestRoleScopeAndOwnershipPolicies(t *testing.T) {
	student := Principal{UserID: "student", Role: RoleStudent}
	departmentAdmin := Principal{
		UserID: "jwc_admin", Role: RoleDepartmentAdmin,
		DepartmentScope: NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentJWC, fact.DepartmentJWC}),
	}
	systemAdmin := Principal{
		UserID: "system_admin", Role: RoleSystemAdmin,
		DepartmentScope: NewDepartmentScope(true, nil), IsSystemAdmin: true,
	}

	if !HasPermission(student, PermissionReadCampusKnowledge) || HasPermission(student, PermissionManageDepartmentDocuments) {
		t.Fatal("student permission policy is incorrect")
	}
	if !CanAccessDepartment(departmentAdmin, fact.DepartmentJWC) || CanAccessDepartment(departmentAdmin, fact.DepartmentCWC) {
		t.Fatal("department admin scope policy is incorrect")
	}
	if !CanAccessDepartment(systemAdmin, fact.DepartmentCWC) || !HasPermission(systemAdmin, PermissionCreateDepartment) {
		t.Fatal("system admin global policy is incorrect")
	}
	effective := IntersectDepartments(
		[]fact.DepartmentID{fact.DepartmentCWC, fact.DepartmentJWC, fact.DepartmentCWC},
		departmentAdmin.DepartmentScope,
	)
	if len(effective) != 1 || effective[0] != fact.DepartmentJWC {
		t.Fatalf("intersection = %v, want [%s]", effective, fact.DepartmentJWC)
	}
	if got := IntersectDepartments(nil, systemAdmin.DepartmentScope); len(got) != 0 {
		t.Fatalf("empty requested scope = %v, want empty", got)
	}
	if !OwnsResource(student, "student") || OwnsResource(systemAdmin, "student") {
		t.Fatal("resource ownership was conflated with role")
	}
	if !CanManageGlobalResource(systemAdmin) || CanManageGlobalResource(departmentAdmin) {
		t.Fatal("global resource policy is incorrect")
	}
	if err := RequireDepartment(departmentAdmin, fact.DepartmentCWC); !errors.Is(err, ErrForbidden) {
		t.Fatalf("RequireDepartment(other) error = %v, want ErrForbidden", err)
	}
}

func TestUserValidationAndPrincipalContext(t *testing.T) {
	now := time.Now().UTC()
	user := User{
		ID: "user_1", Username: "student", DisplayName: "Student", PasswordHash: "hash",
		Role: RoleStudent, Status: UserActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := user.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if _, err := PrincipalFromContext(context.Background()); !errors.Is(err, ErrPrincipalMissing) {
		t.Fatalf("PrincipalFromContext(empty) error = %v, want ErrPrincipalMissing", err)
	}
	principal := Principal{UserID: user.ID, Username: user.Username, Role: user.Role}
	got, err := PrincipalFromContext(ContextWithPrincipal(context.Background(), principal))
	if err != nil || got.UserID != principal.UserID {
		t.Fatalf("PrincipalFromContext() = %#v, %v", got, err)
	}
}

func TestServiceReloadsCurrentStatusAndScopeForExistingToken(t *testing.T) {
	passwordHash, err := HashPassword("admin123")
	if err != nil {
		t.Fatal(err)
	}
	store := newMemoryStore(User{
		ID: "user_jwc", Username: "jwc_admin", DisplayName: "JWC Admin", PasswordHash: passwordHash,
		Role: RoleDepartmentAdmin, Status: UserActive,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}, []fact.DepartmentID{fact.DepartmentJWC})
	manager, err := NewTokenManager(testHMACSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, manager)
	if err != nil {
		t.Fatal(err)
	}

	login, err := service.Login(context.Background(), "jwc_admin", "admin123")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if !login.Principal.DepartmentScope.Contains(fact.DepartmentJWC) {
		t.Fatal("login principal is missing department scope")
	}

	store.setScopes(nil)
	principal, err := service.ResolvePrincipal(context.Background(), login.Token)
	if err != nil {
		t.Fatalf("ResolvePrincipal(after revocation) error = %v", err)
	}
	if principal.DepartmentScope.Contains(fact.DepartmentJWC) || CanAccessDepartment(principal, fact.DepartmentJWC) {
		t.Fatal("revoked department scope survived in token snapshot")
	}

	store.setStatus(UserDisabled)
	if _, err := service.ResolvePrincipal(context.Background(), login.Token); !errors.Is(err, ErrUserDisabled) {
		t.Fatalf("ResolvePrincipal(disabled) error = %v, want ErrUserDisabled", err)
	}
	if _, err := service.Login(context.Background(), "jwc_admin", "admin123"); !errors.Is(err, ErrUserDisabled) {
		t.Fatalf("Login(disabled) error = %v, want ErrUserDisabled", err)
	}
}

func TestServiceHidesUnknownUserAndWrongPasswordBehindInvalidCredentials(t *testing.T) {
	hash, err := HashPassword("student123")
	if err != nil {
		t.Fatal(err)
	}
	store := newMemoryStore(User{
		ID: "student", Username: "student", DisplayName: "Student", PasswordHash: hash,
		Role: RoleStudent, Status: UserActive, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}, nil)
	manager, err := NewTokenManager(testHMACSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, manager)
	if err != nil {
		t.Fatal(err)
	}
	for _, credentials := range [][2]string{{"missing", "student123"}, {"student", "wrong-password"}} {
		if _, err := service.Login(context.Background(), credentials[0], credentials[1]); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("Login(%q) error = %v, want ErrInvalidCredentials", credentials[0], err)
		}
	}
}

func TestStudentPrincipalHasCampusWideKnowledgeScopeWithoutAdminAccess(t *testing.T) {
	hash, err := HashPassword("student123")
	if err != nil {
		t.Fatal(err)
	}
	store := newMemoryStore(User{ID: "student", Username: "student", DisplayName: "Student", PasswordHash: hash,
		Role: RoleStudent, Status: UserActive, CreatedAt: time.Now(), UpdatedAt: time.Now()}, nil)
	manager, err := NewTokenManager(testHMACSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, manager)
	if err != nil {
		t.Fatal(err)
	}
	login, err := service.Login(context.Background(), "student", "student123")
	if err != nil {
		t.Fatal(err)
	}
	if !login.Principal.DepartmentScope.Global || !login.Principal.DepartmentScope.Contains(fact.DepartmentHQAQ) {
		t.Fatalf("student knowledge scope = %#v", login.Principal.DepartmentScope)
	}
	if CanAccessDepartment(login.Principal, fact.DepartmentHQAQ) || HasPermission(login.Principal, PermissionManageDepartmentDocuments) {
		t.Fatal("campus-wide read scope granted an administrative capability")
	}
}

type memoryStore struct {
	mu     sync.RWMutex
	user   User
	scopes []fact.DepartmentID
}

func newMemoryStore(user User, scopes []fact.DepartmentID) *memoryStore {
	return &memoryStore{user: user, scopes: append([]fact.DepartmentID(nil), scopes...)}
}

func (s *memoryStore) FindUserByUsername(_ context.Context, username string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.user.Username != username {
		return User{}, ErrNotFound
	}
	return s.user, nil
}

func (s *memoryStore) GetUser(_ context.Context, id string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.user.ID != id {
		return User{}, ErrNotFound
	}
	return s.user, nil
}

func (s *memoryStore) ListDepartmentScopes(_ context.Context, userID string) ([]fact.DepartmentID, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.user.ID != userID {
		return nil, ErrNotFound
	}
	return append([]fact.DepartmentID(nil), s.scopes...), nil
}

func (s *memoryStore) setScopes(scopes []fact.DepartmentID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scopes = append([]fact.DepartmentID(nil), scopes...)
}

func (s *memoryStore) setStatus(status UserStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.user.Status = status
}

var _ Store = (*memoryStore)(nil)
