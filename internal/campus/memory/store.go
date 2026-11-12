package memory

import "context"

type Store interface {
	Save(context.Context, Record) error
	Get(context.Context, string) (Record, error)
	List(context.Context, Type, string, []string, int) ([]Record, error)
	Delete(context.Context, string, string) error
}
