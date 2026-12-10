// Package event is the event-type registry. Types come from a migration; PLCs
// cannot add them. The registry is loaded once at start-up.
package event

import (
	"context"

	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/model"
)

// Service answers which event types exist and their row ids.
type Service interface {
	Registry() model.Registry
	ID(t model.EventType) (string, bool)
}

type service struct {
	ids map[model.EventType]string
}

// NewService loads the registry from the database.
func NewService(ctx context.Context, db *datastore.DB) (Service, error) {
	ids, err := dbLoadRegistry(ctx, db.Pool)
	if err != nil {
		return nil, err
	}
	return &service{ids: ids}, nil
}

func (s *service) Registry() model.Registry {
	reg := make(model.Registry, len(s.ids))
	for t := range s.ids {
		reg[t] = struct{}{}
	}
	return reg
}

func (s *service) ID(t model.EventType) (string, bool) {
	id, ok := s.ids[t]
	return id, ok
}
