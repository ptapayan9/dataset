// Package customer is customer master data. Customers are created the first
// time a PLC event names them; name is the source id until a real one exists.
package customer

import (
	"fmt"

	"github.com/ptapayan9/dataset/lib/reqctx"
)

// Service finds or creates customer rows by their source (PLC) id.
type Service interface {
	// FindOrCreate returns the row id for sourceID, creating it if new, on
	// rc.Tx(). Returns nil for an empty sourceID. Takes no row lock, so many
	// transactions can reference the same customer at once.
	FindOrCreate(rc *reqctx.Context, sourceID, createdBy string) (*string, error)
	// Lookup returns the id of a customer that already exists; it never creates one.
	// Ingest uses it: customers are master data, and an unknown one is a PLC fault.
	Lookup(rc *reqctx.Context, sourceID string) (id string, found bool, err error)
}

type service struct{}

// NewService returns the customer service.
func NewService() Service { return service{} }

func (service) FindOrCreate(rc *reqctx.Context, sourceID, createdBy string) (*string, error) {
	if sourceID == "" {
		return nil, nil
	}
	id, err := dbFindOrCreate(rc, sourceID, createdBy)
	if err != nil {
		return nil, fmt.Errorf("customer %s: %w", sourceID, err)
	}
	return &id, nil
}

func (service) Lookup(rc *reqctx.Context, sourceID string) (string, bool, error) {
	id, found, err := dbLookup(rc, sourceID)
	if err != nil {
		return "", false, fmt.Errorf("customer %s: %w", sourceID, err)
	}
	return id, found, nil
}
