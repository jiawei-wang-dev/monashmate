package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

type LoginResult struct {
	Token     string
	Principal Principal
}

type Service struct {
	store  Store
	tokens *TokenManager
}

func NewService(store Store, tokens *TokenManager) (*Service, error) {
	if store == nil || tokens == nil {
		return nil, fmt.Errorf("%w: auth store and token manager are required", ErrInvalidArgument)
	}
	return &Service{store: store, tokens: tokens}, nil
}

func (s *Service) Login(ctx context.Context, username, password string) (LoginResult, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return LoginResult{}, ErrInvalidCredentials
	}
	user, err := s.store.FindUserByUsername(ctx, username)
	if errors.Is(err, ErrNotFound) {
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}
	if !VerifyPassword(password, user.PasswordHash) {
		return LoginResult{}, ErrInvalidCredentials
	}
	principal, err := s.principalForUser(ctx, user)
	if err != nil {
		return LoginResult{}, err
	}
	token, err := s.tokens.Issue(principal)
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Token: token, Principal: principal}, nil
}

func (s *Service) ResolvePrincipal(ctx context.Context, token string) (Principal, error) {
	claims, err := s.tokens.Verify(token)
	if err != nil {
		return Principal{}, err
	}
	user, err := s.store.GetUser(ctx, claims.Subject)
	if err != nil {
		return Principal{}, err
	}
	return s.principalForUser(ctx, user)
}

func (s *Service) principalForUser(ctx context.Context, user User) (Principal, error) {
	if user.Status == UserDisabled {
		return Principal{}, ErrUserDisabled
	}
	if user.Status != UserActive || !user.Role.Valid() {
		return Principal{}, fmt.Errorf("%w: invalid current user state", ErrUnavailable)
	}
	departments, err := s.store.ListDepartmentScopes(ctx, user.ID)
	if err != nil {
		return Principal{}, err
	}
	isSystemAdmin := user.Role == RoleSystemAdmin
	// Campus policies are student-readable across departments. Global here is
	// only the knowledge-retrieval scope: role policy still prevents students
	// from managing documents or entering any admin route.
	globalKnowledgeScope := isSystemAdmin || user.Role == RoleStudent
	return Principal{
		UserID:          user.ID,
		Username:        user.Username,
		DisplayName:     user.DisplayName,
		Role:            user.Role,
		DepartmentScope: NewDepartmentScope(globalKnowledgeScope, departments),
		IsSystemAdmin:   isSystemAdmin,
	}, nil
}
