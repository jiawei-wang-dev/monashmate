package session

import (
	"context"
	"errors"
	"fmt"
)

const maxMergeAttempts = 5

type Service struct{ store Store }

func NewService(store Store) (*Service, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: store is required", ErrInvalidArgument)
	}
	return &Service{store: store}, nil
}

func (s *Service) Load(ctx context.Context, sessionID, userID string) (Focus, error) {
	return s.store.Load(ctx, sessionID, userID)
}

func (s *Service) Save(ctx context.Context, focus Focus) (Focus, error) {
	return s.store.Save(ctx, focus)
}

func (s *Service) Merge(ctx context.Context, sessionID, userID string, structured, explicit Patch) (Focus, error) {
	for attempt := 0; attempt < maxMergeAttempts; attempt++ {
		current, err := s.store.Load(ctx, sessionID, userID)
		if errors.Is(err, ErrNotFound) {
			current = Empty(sessionID, userID)
		} else if err != nil {
			return Focus{}, err
		}
		merged := Merge(current, structured, explicit)
		saved, err := s.store.Save(ctx, merged)
		if errors.Is(err, ErrVersionConflict) {
			continue
		}
		return saved, err
	}
	return Focus{}, ErrVersionConflict
}

func (s *Service) Clear(ctx context.Context, sessionID, userID string) error {
	return s.store.Clear(ctx, sessionID, userID)
}
