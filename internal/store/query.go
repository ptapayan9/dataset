package store

import (
	"context"

	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/lib/reqctx"
)

// MaxCycleLimit is the largest page the old read path accepts (bridge, MES-2).
const MaxCycleLimit = cycle.MaxLimit

// CycleSummary delegates to the cycle service (bridge, MES-2).
func (s *Store) CycleSummary(ctx context.Context) (sum Summary, err error) {
	err = s.readTx(ctx, func(rc *reqctx.Context) error { sum, err = s.cycles.Summary(rc); return err })
	return sum, err
}

// ListCycles delegates to the cycle service (bridge, MES-2).
func (s *Store) ListCycles(ctx context.Context, f CycleFilter) (page CyclePage, err error) {
	err = s.readTx(ctx, func(rc *reqctx.Context) error { page, err = s.cycles.List(rc, f); return err })
	return page, err
}

// GetOrder delegates to the order service (bridge, MES-2).
func (s *Store) GetOrder(ctx context.Context, jobID string) (o OrderView, err error) {
	err = s.readTx(ctx, func(rc *reqctx.Context) error { o, err = s.orders.Get(rc, jobID); return err })
	return o, err
}

// FaultSummary counts ingest faults by code.
func (s *Store) FaultSummary(ctx context.Context) ([]FaultCount, error) {
	return s.faults.Summary(reqctx.New(ctx, "", nil, nil))
}
