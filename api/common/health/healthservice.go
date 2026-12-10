// Package health serves liveness and readiness.
package health

import (
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/reqctx"
)

// Service reports whether the service's dependencies are reachable.
type Service interface {
	Ping(rc *reqctx.Context) error
}

type service struct {
	db *datastore.DB
}

// NewService returns the health service.
func NewService(db *datastore.DB) Service { return &service{db: db} }

func (s *service) Ping(rc *reqctx.Context) error { return dbPing(rc, s.db) }
