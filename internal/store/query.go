package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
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

// GetOrder returns the order for jobID with its event history and
// per-component results, or ErrNotFound.
func (s *Store) GetOrder(ctx context.Context, jobID string) (OrderView, error) {
	var o OrderView
	var orderID string
	err := s.pool.QueryRow(ctx, `
		SELECT o.id, o.source_id, o.state, e.name, o.last_event_at, c.source_id, p.source_id,
		       o.target_due, o.target_quantity::float8, o.unit_price_estimate::float8, o.metadata
		FROM manufacturing_order o
		LEFT JOIN event e ON e.id = o.last_event
		LEFT JOIN customer c ON c.id = o.customer_id
		LEFT JOIN part p ON p.id = o.part_id
		WHERE o.source_id = $1`, jobID).
		Scan(&orderID, &o.JobID, &o.State, &o.LastEvent, &o.LastEventAt, &o.CustomerID, &o.PartID,
			&o.TargetDue, &o.TargetQuantity, &o.UnitPriceEstimate, &o.Metadata)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderView{}, fmt.Errorf("get order %s: %w", jobID, ErrNotFound)
	}
	if err != nil {
		return OrderView{}, fmt.Errorf("get order %s: %w", jobID, err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT me.source_id, e.name, me.machine_id, me.quantity::float8, me.occurred_at
		FROM manufacturing_order_event me JOIN event e ON e.id = me.event
		WHERE me.order_id = $1 ORDER BY me.occurred_at, me.source_id`, orderID)
	if err != nil {
		return OrderView{}, fmt.Errorf("get order %s events: %w", jobID, err)
	}
	if o.Events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[OrderEvent]); err != nil {
		return OrderView{}, fmt.Errorf("get order %s events: %w", jobID, err)
	}

	rows, err = s.pool.Query(ctx, `
		SELECT p.source_id,
		       count(*) FILTER (WHERE c.status = 'passed'),
		       count(*) FILTER (WHERE c.status = 'failed'),
		       count(*) FILTER (WHERE c.status = 'open'),
		       count(*) FILTER (WHERE c.status = 'missing_start')
		FROM cycle c JOIN part p ON p.id = c.component_part_id
		WHERE c.order_id = $1 GROUP BY p.source_id ORDER BY p.source_id`, orderID)
	if err != nil {
		return OrderView{}, fmt.Errorf("get order %s components: %w", jobID, err)
	}
	if o.Components, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ComponentSummary]); err != nil {
		return OrderView{}, fmt.Errorf("get order %s components: %w", jobID, err)
	}
	return o, nil
}

// FaultSummary counts ingest faults by code.
func (s *Store) FaultSummary(ctx context.Context) ([]FaultCount, error) {
	return s.faults.Summary(reqctx.New(ctx, "", nil, nil))
}
