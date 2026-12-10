// Package part is part master data: parts named by PLC events and their
// components (parts whose parent is the order's part).
package part

import (
	"fmt"

	"github.com/ptapayan9/dataset/lib/reqctx"
)

// Service finds or creates parts by their source (PLC) id.
type Service interface {
	// FindOrCreate returns the row id for sourceID, creating it if new, on
	// rc.Tx(). parentID makes the part a component of another part. Returns nil
	// for an empty sourceID. Takes no row lock.
	FindOrCreate(rc *reqctx.Context, sourceID, material string, parentID *string, createdBy string) (*string, error)
	// Lookup returns the id of a part that already exists; it never creates one.
	// Ingest uses it: parts are master data, and an unknown one is a PLC fault.
	Lookup(rc *reqctx.Context, sourceID string) (id string, found bool, err error)
}

type service struct{}

// NewService returns the part service.
func NewService() Service { return service{} }

func (service) FindOrCreate(rc *reqctx.Context, sourceID, material string, parentID *string, createdBy string) (*string, error) {
	if sourceID == "" {
		return nil, nil
	}
	id, err := dbFindOrCreate(rc, sourceID, material, parentID, createdBy)
	if err != nil {
		return nil, fmt.Errorf("part %s: %w", sourceID, err)
	}
	return &id, nil
}

func (service) Lookup(rc *reqctx.Context, sourceID string) (string, bool, error) {
	id, found, err := dbLookup(rc, sourceID)
	if err != nil {
		return "", false, fmt.Errorf("part %s: %w", sourceID, err)
	}
	return id, found, nil
}
