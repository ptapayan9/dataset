package cycle

import (
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

type cycleHalf struct {
	cycleID, orderID, machineID, createdBy string
	componentID                            *string
	startedAt, completedAt                 *time.Time
	quantity, cycleTime                    *float64
	failure                                []byte
}

type cycleRow struct {
	id              string
	start, end      *time.Time
	reportedSeconds *float64
}

// dbUpsertHalf writes one half; the upsert row-locks the cycle, so the two
// halves of a cycle apply one at a time.
func dbUpsertHalf(rc *reqctx.Context, h cycleHalf) (cycleRow, error) {
	var r cycleRow
	err := rc.Tx().QueryRow(rc, `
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
		xid.New().String(), h.cycleID, h.orderID, h.componentID, h.machineID, h.startedAt, h.completedAt,
		h.quantity, h.cycleTime, h.failure, string(model.CycleOpen), h.createdBy).
		Scan(&r.id, &r.start, &r.end, &r.reportedSeconds)
	return r, err
}

func dbSetEvaluation(rc *reqctx.Context, id string, status model.CycleStatus, deviation int, duration *int) error {
	_, err := rc.Tx().Exec(rc, `UPDATE cycle SET status = $2, deviation_seconds = $3, duration_seconds = $4 WHERE id = $1`,
		id, string(status), deviation, duration)
	return err
}

func dbMachineSummaries(rc *reqctx.Context) ([]model.MachineSummary, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT COALESCE(machine_id, ''),
		       count(*) FILTER (WHERE status = 'passed'),
		       count(*) FILTER (WHERE status = 'failed'),
		       count(*) FILTER (WHERE status = 'open'),
		       count(*) FILTER (WHERE status = 'missing_start'),
		       COALESCE(avg(duration_seconds), 0)::float8,
		       COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_seconds), 0)::float8
		FROM cycle GROUP BY 1 ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[model.MachineSummary])
}

// dbList reads cycles with their job and component source ids (joins read
// tables owned by order and part; cycle writes only its own table).
func dbList(rc *reqctx.Context, f model.CycleFilter, limit int) ([]model.Cycle, []string, error) {
	rows, err := rc.Tx().Query(rc, `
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
		LIMIT $6`, f.Status, f.MachineID, f.JobID, f.ComponentID, f.Cursor, limit)
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	cycles, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (model.Cycle, error) {
		var c model.Cycle
		var id string
		var deviation int
		err := r.Scan(&id, &c.CycleID, &c.JobID, &c.ComponentID, &c.MachineID, &c.Status,
			&c.StartedAt, &c.CompletedAt, &c.DurationSeconds, &deviation, &c.Quantity, &c.Failure)
		c.DeviationSeconds = &deviation
		ids = append(ids, id)
		return c, err
	})
	return cycles, ids, err
}
