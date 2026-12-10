package benchmark

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// ResetScratch empties the capacity-test schema before a run (the event
// registry and admin actor are seeded reference data and stay), then loads the
// synthetic master data the generated lines refer to.
func ResetScratch(ctx context.Context, scratch *datastore.DB) error {
	b := &pgx.Batch{}
	b.Queue(`TRUNCATE cycle, manufacturing_order_event, ingest_fault, manufacturing_order, part, customer CASCADE`)
	b.Queue(`DELETE FROM actor WHERE source_id <> 'admin'`)
	b.Queue(`INSERT INTO customer (id, source_id, name, created_by) VALUES ('bench_cust', 'bench_cust', 'bench_cust', 'benchmark')`)
	b.Queue(`
		INSERT INTO part (id, source_id, partnumber, material, created_by)
		SELECT 'p_' || s, s, s, 'carbon_fiber_epoxy', 'benchmark'
		FROM (SELECT format('bpart_%s', lpad(n::text, 3, '0')) AS s FROM generate_series(0, $1::int - 1) n) x`, benchParts)
	b.Queue(`
		INSERT INTO part (id, source_id, partnumber, material, parent_part_id, created_by)
		SELECT 'c_' || p.source_id || '-c' || lpad(c::text, 2, '0'), p.source_id || '-c' || lpad(c::text, 2, '0'),
		       p.source_id || '-c' || lpad(c::text, 2, '0'), 'carbon_fiber_epoxy', p.id, 'benchmark'
		FROM part p, generate_series(1, $1::int) c WHERE p.parent_part_id IS NULL`, componentsPerPart)
	return scratch.Pool.SendBatch(ctx, b).Close()
}

// dbInsertRun saves a result on the pool: a run has no request transaction
// (its route is TxNone because it can take tens of seconds).
func dbInsertRun(ctx context.Context, db *datastore.DB, r model.BenchmarkRun) error {
	_, err := db.Pool.Exec(ctx, `
		INSERT INTO benchmark_run (id, started_at, lines, concurrency, batch_size, requests, duration_seconds,
			lines_per_second, mb_per_second, bytes_sent, accepted, rejected, errors,
			latency_p50_ms, latency_p95_ms, latency_p99_ms, parse_us_per_line)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
		r.ID, r.StartedAt, r.Lines, r.Concurrency, r.BatchSize, r.Requests, r.DurationSeconds,
		r.LinesPerSecond, r.MBPerSecond, r.BytesSent, r.Accepted, r.Rejected, r.Errors,
		r.LatencyMs.P50, r.LatencyMs.P95, r.LatencyMs.P99, r.ParseUsPerLine)
	return err
}

func dbRuns(rc *reqctx.Context, limit int) ([]model.BenchmarkRun, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT id, started_at, lines, concurrency, batch_size, requests, duration_seconds, lines_per_second,
		       mb_per_second, bytes_sent, accepted, rejected, errors, latency_p50_ms, latency_p95_ms, latency_p99_ms, parse_us_per_line
		FROM benchmark_run ORDER BY started_at DESC, id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (model.BenchmarkRun, error) {
		var b model.BenchmarkRun
		err := r.Scan(&b.ID, &b.StartedAt, &b.Lines, &b.Concurrency, &b.BatchSize, &b.Requests, &b.DurationSeconds,
			&b.LinesPerSecond, &b.MBPerSecond, &b.BytesSent, &b.Accepted, &b.Rejected, &b.Errors,
			&b.LatencyMs.P50, &b.LatencyMs.P95, &b.LatencyMs.P99, &b.ParseUsPerLine)
		return b, err
	})
	if runs == nil {
		runs = []model.BenchmarkRun{}
	}
	return runs, err
}

// dbPoolStats reads the main connection pool's counters.
func dbPoolStats(db *datastore.DB) model.PoolStats {
	st := db.Pool.Stat()
	return model.PoolStats{
		MaxConns: st.MaxConns(), TotalConns: st.TotalConns(), AcquiredConns: st.AcquiredConns(), IdleConns: st.IdleConns(),
		AcquireCount: st.AcquireCount(), EmptyAcquireCount: st.EmptyAcquireCount(),
		AcquireWaitMs: float64(st.AcquireDuration()) / float64(time.Millisecond),
	}
}
