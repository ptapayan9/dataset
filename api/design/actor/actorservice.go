// Package actor is who performed an event: an operator, an inspector or a
// machine. Seeded with the system actor "admin".
package actor

import (
	"fmt"

	"github.com/ptapayan9/dataset/lib/reqctx"
)

// Service finds or creates actor rows by their source (PLC) id.
type Service interface {
	// FindOrCreate returns the row id for sourceID, creating it if new, on
	// rc.Tx(). Returns nil for an empty sourceID. Takes no row lock, so many
	// transactions can reference the same actor at once.
	FindOrCreate(rc *reqctx.Context, sourceID, createdBy string) (*string, error)
}

type service struct{}

// NewService returns the actor service.
func NewService() Service { return service{} }

func (service) FindOrCreate(rc *reqctx.Context, sourceID, createdBy string) (*string, error) {
	if sourceID == "" {
		return nil, nil
	}
	id, err := dbFindOrCreate(rc, sourceID, createdBy)
	if err != nil {
		return nil, fmt.Errorf("actor %s: %w", sourceID, err)
	}
	return &id, nil
}
