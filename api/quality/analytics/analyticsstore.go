package analytics

import (
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// Every query reads cycle (and joins order/part for names); analytics writes
// nothing. orderID "" means the whole floor.

func dbCycleStats(rc *reqctx.Context, orderID string) (cycles, passed, failed int, q model.Latency, err error) {
	var p []float64
	err = rc.Tx().QueryRow(rc, `
		SELECT count(*),
		       count(*) FILTER (WHERE status = 'passed'),
		       count(*) FILTER (WHERE status = 'failed'),
		       COALESCE(percentile_cont(ARRAY[0.5, 0.95, 0.99]) WITHIN GROUP (ORDER BY duration_seconds)
		                FILTER (WHERE duration_seconds IS NOT NULL), ARRAY[0, 0, 0]::float8[])
		FROM cycle WHERE ($1 = '' OR order_id = $1)`, orderID).Scan(&cycles, &passed, &failed, &p)
	if err == nil && len(p) == 3 {
		q = model.Latency{P50: p[0], P95: p[1], P99: p[2]}
	}
	return cycles, passed, failed, q, err
}

func dbTopReasons(rc *reqctx.Context, limit int) ([]model.ReasonCount, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT failure->>'reason_code', count(*), round(avg(deviation_seconds))::float8
		FROM cycle WHERE status = 'failed' AND failure ? 'reason_code'
		GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, pgx.RowToStructByPos[model.ReasonCount])
}

func dbWorstPresses(rc *reqctx.Context, limit int) ([]model.MachineFailure, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT COALESCE(machine_id, ''),
		       count(*) FILTER (WHERE status = 'failed') AS failed,
		       COALESCE(count(*) FILTER (WHERE status = 'passed')::float8 /
		                NULLIF(count(*) FILTER (WHERE status IN ('passed', 'failed')), 0), 0),
		       COALESCE(round(avg(deviation_seconds) FILTER (WHERE status = 'failed')), 0)::float8
		FROM cycle GROUP BY 1 ORDER BY failed DESC, 1 LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, pgx.RowToStructByPos[model.MachineFailure])
}

func dbToolChanges(rc *reqctx.Context, orderID string, limit int) ([]model.ToolDelay, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT p->'details'->>'old_tool',
		       count(*),
		       sum((p->>'seconds')::int)::int,
		       COALESCE(round(avg((p->'details'->>'tool_wait_seconds')::numeric)), 0)::float8,
		       avg(CASE WHEN p->'details'->>'reason' IN ('worn', 'broken') THEN 1 ELSE 0 END)::float8
		FROM cycle c, jsonb_array_elements(c.failure->'phases') p
		WHERE jsonb_typeof(c.failure->'phases') = 'array' AND p->>'phase' = 'tool_change'
		  AND p->'details' ? 'old_tool' AND ($1 = '' OR c.order_id = $1)
		GROUP BY 1 ORDER BY 3 DESC, 1 LIMIT $2`, orderID, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, pgx.RowToStructByPos[model.ToolDelay])
}

func dbTopAlarms(rc *reqctx.Context, orderID string, limit int) ([]model.AlarmCount, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT a->>'code', COALESCE(a->>'message', ''), count(*)::int
		FROM cycle c, jsonb_array_elements(c.failure->'phases') p, jsonb_array_elements(p->'alarms') a
		WHERE jsonb_typeof(c.failure->'phases') = 'array' AND jsonb_typeof(p->'alarms') = 'array'
		  AND ($1 = '' OR c.order_id = $1)
		GROUP BY 1, 2 ORDER BY 3 DESC, 1 LIMIT $2`, orderID, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, pgx.RowToStructByPos[model.AlarmCount])
}

func dbPhaseTotals(rc *reqctx.Context, orderID string) ([]model.PhaseTotal, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT p->>'phase', sum((p->>'seconds')::int)::int
		FROM cycle c, jsonb_array_elements(c.failure->'phases') p
		WHERE jsonb_typeof(c.failure->'phases') = 'array' AND ($1 = '' OR c.order_id = $1)
		GROUP BY 1 ORDER BY 2 DESC, 1`, orderID)
	if err != nil {
		return nil, err
	}
	return collect(rows, pgx.RowToStructByPos[model.PhaseTotal])
}

func dbJobHeader(rc *reqctx.Context, jobID string) (model.JobAnalytics, string, bool, error) {
	j := model.JobAnalytics{JobID: jobID}
	var orderID string
	err := rc.Tx().QueryRow(rc, `
		SELECT o.id, o.state, p.source_id, c.source_id
		FROM manufacturing_order o
		LEFT JOIN part p ON p.id = o.part_id
		LEFT JOIN customer c ON c.id = o.customer_id
		WHERE o.source_id = $1`, jobID).Scan(&orderID, &j.State, &j.PartID, &j.CustomerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.JobAnalytics{}, "", false, nil
	}
	return j, orderID, err == nil, err
}

func dbTimeline(rc *reqctx.Context, orderID string, limit int) ([]model.CyclePoint, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT c.cycle_id, c.completed_at, c.duration_seconds, c.status, COALESCE(c.machine_id, ''), p.source_id
		FROM cycle c JOIN part p ON p.id = c.component_part_id
		WHERE c.order_id = $1 AND c.completed_at IS NOT NULL AND c.duration_seconds IS NOT NULL
		ORDER BY c.completed_at, c.cycle_id LIMIT $2`, orderID, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, pgx.RowToStructByPos[model.CyclePoint])
}

func dbComponents(rc *reqctx.Context, orderID string) ([]model.ComponentSummary, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT p.source_id,
		       count(*) FILTER (WHERE c.status = 'passed'),
		       count(*) FILTER (WHERE c.status = 'failed'),
		       count(*) FILTER (WHERE c.status = 'open'),
		       count(*) FILTER (WHERE c.status = 'missing_start')
		FROM cycle c JOIN part p ON p.id = c.component_part_id
		WHERE c.order_id = $1 GROUP BY 1 ORDER BY 1`, orderID)
	if err != nil {
		return nil, err
	}
	return collect(rows, pgx.RowToStructByPos[model.ComponentSummary])
}

func dbMachines(rc *reqctx.Context, orderID string) ([]string, error) {
	rows, err := rc.Tx().Query(rc, `SELECT DISTINCT machine_id FROM cycle WHERE order_id = $1 AND machine_id IS NOT NULL ORDER BY 1`, orderID)
	if err != nil {
		return nil, err
	}
	return collect(rows, pgx.RowTo[string])
}

// collect is pgx.CollectRows that returns an empty slice, not nil, so JSON is [].
func collect[T any](rows pgx.Rows, fn pgx.RowToFunc[T]) ([]T, error) {
	out, err := pgx.CollectRows(rows, fn)
	if out == nil {
		out = []T{}
	}
	return out, err
}
