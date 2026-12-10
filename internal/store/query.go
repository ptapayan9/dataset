package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Cycle list paging limits.
const (
	DefaultCycleLimit = 50
	MaxCycleLimit     = 500
)

// CycleSummary returns totals and per-machine cycle results.
func (s *Store) CycleSummary(ctx context.Context) (Summary, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(machine_id, ''),
		       count(*) FILTER (WHERE status = 'passed'),
		       count(*) FILTER (WHERE status = 'failed'),
		       count(*) FILTER (WHERE status = 'open'),
		       count(*) FILTER (WHERE status = 'missing_start'),
		       COALESCE(avg(duration_seconds), 0)::float8,
		       COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_seconds), 0)::float8
		FROM cycle GROUP BY 1 ORDER BY 1`)
	if err != nil {
		return Summary{}, fmt.Errorf("cycle summary: %w", err)
	}
	machines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (MachineSummary, error) {
		var m MachineSummary
		err := r.Scan(&m.MachineID, &m.Passed, &m.Failed, &m.Open, &m.MissingStart, &m.AvgSeconds, &m.P95Seconds)
		return m, err
	})
	if err != nil {
		return Summary{}, fmt.Errorf("cycle summary: %w", err)
	}
	sum := Summary{Machines: machines}
	for _, m := range machines {
		sum.Passed += m.Passed
		sum.Failed += m.Failed
		sum.Open += m.Open
		sum.MissingStart += m.MissingStart
	}
	sum.Total = sum.Passed + sum.Failed + sum.Open + sum.MissingStart
	if done := sum.Passed + sum.Failed; done > 0 {
		sum.PassRate = float64(sum.Passed) / float64(done)
	}
	return sum, nil
}

// ListCycles returns a page of cycles matching f, in creation order.
func (s *Store) ListCycles(ctx context.Context, f CycleFilter) (CyclePage, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultCycleLimit
	}
	limit = min(limit, MaxCycleLimit)
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.cycle_id, o.source_id, p.source_id, COALESCE(c.machine_id, ''), c.status,
		       c.started_at, c.completed_at, c.duration_seconds, c.deviation_seconds, c.quantity::float8, c.failure
		FROM cycle c
		JOIN manufacturing_order o ON o.id = c.order_id
		JOIN part p ON p.id = c.component_part_id
		WHERE ($1 = '' OR c.status = $1)
		  AND ($2 = '' OR c.machine_id = $2)
		  AND ($3 = '' OR o.source_id = $3)
		  AND ($4 = '' OR p.source_id = $4)
		  AND ($5 = '' OR c.id > $5)
		ORDER BY c.id
		LIMIT $6`, f.Status, f.MachineID, f.JobID, f.ComponentID, f.Cursor, limit+1)
	if err != nil {
		return CyclePage{}, fmt.Errorf("list cycles: %w", err)
	}
	var ids []string
	cycles, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Cycle, error) {
		var c Cycle
		var id string
		var deviation int
		err := r.Scan(&id, &c.CycleID, &c.JobID, &c.ComponentID, &c.MachineID, &c.Status,
			&c.StartedAt, &c.CompletedAt, &c.DurationSeconds, &deviation, &c.Quantity, &c.Failure)
		c.DeviationSeconds = &deviation
		ids = append(ids, id)
		return c, err
	})
	if err != nil {
		return CyclePage{}, fmt.Errorf("list cycles: %w", err)
	}
	page := CyclePage{Cycles: cycles}
	if len(cycles) > limit {
		page.Cycles = cycles[:limit]
		page.NextCursor = ids[limit-1]
	}
	if page.Cycles == nil {
		page.Cycles = []Cycle{}
	}
	return page, nil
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
	rows, err := s.pool.Query(ctx, `SELECT code, count(*) FROM ingest_fault GROUP BY code ORDER BY code`)
	if err != nil {
		return nil, fmt.Errorf("fault summary: %w", err)
	}
	counts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[FaultCount])
	if err != nil {
		return nil, fmt.Errorf("fault summary: %w", err)
	}
	if counts == nil {
		counts = []FaultCount{}
	}
	return counts, nil
}
