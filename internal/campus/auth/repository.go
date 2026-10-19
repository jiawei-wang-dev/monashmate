package auth

import (
	"context"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type Store interface {
	FindUserByUsername(context.Context, string) (User, error)
	GetUser(context.Context, string) (User, error)
	ListDepartmentScopes(context.Context, string) ([]fact.DepartmentID, error)
}
