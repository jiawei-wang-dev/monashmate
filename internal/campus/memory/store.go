package memory

import "context"

type Store interface {
	Save(context.Context, Record) error
	List(context.Context, Type, string, []string, int) ([]Record, error)
}
