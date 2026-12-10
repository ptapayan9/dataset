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
// registry and admin actor are seeded reference data and stay).
func ResetScratch(ctx context.Context, scratch *datastore.DB) error {
	_, err := scratch.Pool.Exec(ctx, `
		TRUNCATE cycle, manufacturing_order_event, ingest_fault, manufacturing_order, part, customer CASCADE;
		DELETE FROM actor WHERE source_id <> 'admin';`)
	return err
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
