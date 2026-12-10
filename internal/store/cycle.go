package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/internal/plc"
)

// cycleTimeTolerance is how far the timestamp-derived duration may differ from
// the PLC's reported cycle_time_seconds before it's flagged.
const cycleTimeTolerance = 1.0 // seconds

// upsertCycle records one half of a component cycle (start or completion) and
// re-evaluates its status once both halves are present. Either half may arrive
// first. The upsert row-locks the cycle, so the two halves apply one at a time.
func (s *Store) upsertCycle(ctx context.Context, tx pgx.Tx, orderID string, parentPartID *string, e plc.Event, createdBy string) ([]plc.Fault, error) {
	componentID, err := findOrCreate(ctx, tx,
		`INSERT INTO part (id, source_id, partnumber, material, created_by, parent_part_id) VALUES ($1, $2, $2, NULLIF($4, ''), $3, $5) ON CONFLICT (source_id) DO NOTHING`,
		`SELECT id FROM part WHERE source_id = $1`, e.ComponentID, createdBy, e.Material, parentPartID)
	if err != nil {
		return nil, fmt.Errorf("component: %w", err)
	}

	var startedAt, completedAt *time.Time
	var quantity, cycleTime *float64
	var failure []byte
	if e.Type == plc.TypeCycleStart {
		startedAt = &e.Timestamp
	} else {
		completedAt = &e.Timestamp
		quantity = &e.Quantity
		cycleTime = e.CycleTimeSeconds
		if f, ok := e.Metadata["failure"]; ok && f != nil {
			if failure, err = json.Marshal(f); err != nil {
				return nil, fmt.Errorf("failure breakdown: %w", err)
			}
		}
	}

	var (
		id               string
		start, end       *time.Time
		reportedCycleSec *float64
	)
	err = tx.QueryRow(ctx, `
		INSERT INTO cycle (id, cycle_id, order_id, component_part_id, machine_id, started_at, completed_at,
		                   quantity, cycle_time_seconds, failure, status, created_by)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (cycle_id) DO UPDATE SET
			started_at         = COALESCE(EXCLUDED.started_at, cycle.started_at),
			completed_at       = COALESCE(EXCLUDED.completed_at, cycle.completed_at),
			quantity           = COALESCE(EXCLUDED.quantity, cycle.quantity),
			cycle_time_seconds = COALESCE(EXCLUDED.cycle_time_seconds, cycle.cycle_time_seconds),
			failure            = COALESCE(EXCLUDED.failure, cycle.failure),
			machine_id         = COALESCE(cycle.machine_id, EXCLUDED.machine_id),
			updated_at         = now()
		RETURNING id, started_at, completed_at, cycle_time_seconds::float8`,
		xid.New().String(), e.CycleID, orderID, componentID, e.MachineID, startedAt, completedAt,
		quantity, cycleTime, failure, string(plc.CycleOpen), createdBy).
		Scan(&id, &start, &end, &reportedCycleSec)
	if err != nil {
		return nil, fmt.Errorf("upsert: %w", err)
	}

	status, deviation := plc.EvaluateCycle(start, end, s.window)
	var duration *int
	var faults []plc.Fault
	if start != nil && end != nil {
		d := int(end.Sub(*start).Seconds())
		duration = &d
		if reportedCycleSec != nil && math.Abs(float64(d)-*reportedCycleSec) > cycleTimeTolerance {
			faults = append(faults, plc.Fault{Code: plc.CodeCycleTimeMismatch,
				Detail: fmt.Sprintf("cycle %s: timestamps give %ds, PLC reported %.0fs", e.CycleID, d, *reportedCycleSec)})
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE cycle SET status = $2, deviation_seconds = $3, duration_seconds = $4 WHERE id = $1`,
		id, string(status), deviation, duration); err != nil {
		return nil, fmt.Errorf("evaluate: %w", err)
	}
	return faults, nil
}
