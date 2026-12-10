// Package fault records bad PLC data (rejected lines and soft faults) so it is
// never dropped silently, and summarises it.
package fault

import (
	"fmt"

	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// Service records and counts ingest faults.
type Service interface {
	// Record stores one fault. It writes on rc.Tx() when a transaction is open
	// (soft faults, inside the line's transaction) and on the pool otherwise
	// (rejected lines, which have no transaction).
	Record(rc *reqctx.Context, requestID, sourceID string, code errorhandler.Code, detail string, raw []byte) error
	Summary(rc *reqctx.Context) ([]model.FaultCount, error)
}

type service struct {
	db *datastore.DB
}

// NewService returns the fault service.
func NewService(db *datastore.DB) Service { return &service{db: db} }

func (s *service) Record(rc *reqctx.Context, requestID, sourceID string, code errorhandler.Code, detail string, raw []byte) error {
	if err := dbInsertFault(rc, s.q(rc), requestID, sourceID, code, detail, raw); err != nil {
		return fmt.Errorf("fault: record %s: %w", code, err)
	}
	return nil
}

func (s *service) Summary(rc *reqctx.Context) ([]model.FaultCount, error) {
	counts, err := dbSummary(rc, s.q(rc))
	if err != nil {
		return nil, fmt.Errorf("fault: summary: %w", err)
	}
	return counts, nil
}

func (s *service) q(rc *reqctx.Context) querier {
	if tx := rc.Tx(); tx != nil {
		return tx
	}
	return s.db.Pool
}
