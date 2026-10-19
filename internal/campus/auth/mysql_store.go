package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type MySQLStore struct {
	db *sql.DB
}

func NewMySQLStore(db *sql.DB) (*MySQLStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database is required", ErrInvalidArgument)
	}
	return &MySQLStore{db: db}, nil
}

func (s *MySQLStore) FindUserByUsername(ctx context.Context, username string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, userSelect+" WHERE username = ?", username))
}

func (s *MySQLStore) GetUser(ctx context.Context, id string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, userSelect+" WHERE id = ?", id))
}

func (s *MySQLStore) ListDepartmentScopes(ctx context.Context, userID string) ([]fact.DepartmentID, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT department_id
		FROM campus_user_department_scopes
		WHERE user_id = ?
		ORDER BY department_id`, userID)
	if err != nil {
		return nil, unavailable("list user department scopes", err)
	}
	defer rows.Close()
	departments := make([]fact.DepartmentID, 0)
	for rows.Next() {
		var departmentID fact.DepartmentID
		if err := rows.Scan(&departmentID); err != nil {
			return nil, unavailable("scan user department scope", err)
		}
		departments = append(departments, departmentID)
	}
	if err := rows.Err(); err != nil {
		return nil, unavailable("iterate user department scopes", err)
	}
	return departments, nil
}

const userSelect = `
	SELECT id, username, display_name, password_hash, role, status, created_at, updated_at
	FROM campus_users`

type scanner interface {
	Scan(...any) error
}

func scanUser(row scanner) (User, error) {
	var user User
	var role, status string
	if err := row.Scan(
		&user.ID,
		&user.Username,
		&user.DisplayName,
		&user.PasswordHash,
		&role,
		&status,
		&user.CreatedAt,
		&user.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, unavailable("scan campus user", err)
	}
	user.Role = Role(role)
	user.Status = UserStatus(status)
	return user, nil
}

func unavailable(operation string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, operation, err)
}

var _ Store = (*MySQLStore)(nil)
