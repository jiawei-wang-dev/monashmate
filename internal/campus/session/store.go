package session

import "context"

type Store interface {
	Load(context.Context, string, string) (Focus, error)
	Save(context.Context, Focus) (Focus, error)
	Clear(context.Context, string, string) error
}
