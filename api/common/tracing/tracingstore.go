package tracing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

var traceColumns = []string{"id", "request_id", "run_id", "line", "xid", "event_type", "job_id", "part_id", "customer_id",
	"machine_id", "cycle_id", "component_id", "status", "code", "message", "started_at", "duration_us", "spans", "soft_faults", "payload"}

// clean makes text storable: Postgres text rejects NUL and invalid UTF-8.
func clean(s string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", "\\u0000"), "�")
}

// dbInsert bulk-loads traces with COPY (one round trip per batch).
func dbInsert(ctx context.Context, db *datastore.DB, traces []model.Trace) error {
	rows := make([][]any, 0, len(traces))
	for _, t := range traces {
		spans, err := json.Marshal(t.Spans)
		if err != nil {
			return err
		}
		soft := []byte("[]")
		if len(t.SoftFaults) > 0 {
			if soft, err = json.Marshal(t.SoftFaults); err != nil {
				return err
			}
		}
		rows = append(rows, []any{t.ID, clean(t.RequestID), clean(t.RunID), t.Line, clean(t.XID), clean(t.EventType),
			clean(t.JobID), clean(t.PartID), clean(t.CustomerID), clean(t.MachineID), clean(t.CycleID), clean(t.ComponentID),
			t.Status, t.Code, clean(t.Message), t.StartedAt, t.DurationUs, spans, soft, clean(t.Payload)})
	}
	_, err := db.Pool.CopyFrom(ctx, pgx.Identifier{"trace"}, traceColumns, pgx.CopyFromRows(rows))
	return err
}

const listColumns = `id, request_id, run_id, line, xid, event_type, job_id, part_id, customer_id, machine_id, cycle_id,
	component_id, status, code, message, started_at, duration_us`

func scanSummary(r pgx.CollectableRow) (model.Trace, error) {
	var t model.Trace
	err := r.Scan(&t.ID, &t.RequestID, &t.RunID, &t.Line, &t.XID, &t.EventType, &t.JobID, &t.PartID, &t.CustomerID,
		&t.MachineID, &t.CycleID, &t.ComponentID, &t.Status, &t.Code, &t.Message, &t.StartedAt, &t.DurationUs)
	return t, err
}

func dbList(rc *reqctx.Context, f model.TraceFilter, limit int) ([]model.Trace, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT `+listColumns+` FROM trace
		WHERE ($1 = '' OR status = $1) AND ($2 = '' OR code = $2) AND ($3 = '' OR job_id = $3)
		  AND ($4 = '' OR cycle_id = $4) AND ($5 = '' OR part_id = $5) AND ($6 = '' OR machine_id = $6)
		  AND ($7 = '' OR xid = $7) AND ($8 = '' OR request_id = $8) AND ($9 = '' OR run_id = $9)
		  AND ($10 = '' OR xid LIKE $10 || '%' OR job_id = $10 OR part_id = $10 OR cycle_id = $10
		       OR machine_id = $10 OR request_id = $10 OR run_id = $10 OR code = $10)
		  AND ($11 = '' OR id < $11)
		ORDER BY id DESC LIMIT $12`,
		f.Status, f.Code, f.JobID, f.CycleID, f.PartID, f.MachineID, f.XID, f.RequestID, f.RunID, f.Query, f.Cursor, limit)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, scanSummary)
	if out == nil {
		out = []model.Trace{}
	}
	return out, err
}

func dbGet(rc *reqctx.Context, id string) (model.Trace, bool, error) {
	var t model.Trace
	var spans, soft []byte
	err := rc.Tx().QueryRow(rc, `SELECT `+listColumns+`, spans, soft_faults, payload FROM trace WHERE id = $1`, id).
		Scan(&t.ID, &t.RequestID, &t.RunID, &t.Line, &t.XID, &t.EventType, &t.JobID, &t.PartID, &t.CustomerID,
			&t.MachineID, &t.CycleID, &t.ComponentID, &t.Status, &t.Code, &t.Message, &t.StartedAt, &t.DurationUs,
			&spans, &soft, &t.Payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Trace{}, false, nil
	}
	if err != nil {
		return model.Trace{}, false, err
	}
	if err := json.Unmarshal(spans, &t.Spans); err != nil {
		return model.Trace{}, false, err
	}
	if err := json.Unmarshal(soft, &t.SoftFaults); err != nil {
		return model.Trace{}, false, err
	}
	return t, true, nil
}

func dbSummary(rc *reqctx.Context, windowMins, facets int) (model.TraceSummary, error) {
	var sum model.TraceSummary
	since := time.Now().Add(-time.Duration(windowMins) * time.Minute)
	if err := rc.Tx().QueryRow(rc, `SELECT count(*) FROM trace WHERE started_at >= $1`, since).Scan(&sum.Total); err != nil {
		return sum, err
	}
	named := func(sql string, args ...any) ([]model.NamedCount, error) {
		rows, err := rc.Tx().Query(rc, sql, args...)
		if err != nil {
			return nil, err
		}
		out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[model.NamedCount])
		if out == nil {
			out = []model.NamedCount{}
		}
		return out, err
	}
	var err error
	if sum.ByStatus, err = named(`SELECT status, count(*)::int FROM trace WHERE started_at >= $1 GROUP BY 1 ORDER BY 2 DESC`, since); err != nil {
		return sum, err
	}
	if sum.ByCode, err = named(`SELECT code, count(*)::int FROM trace WHERE started_at >= $1 AND code <> '' GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT $2`, since, facets); err != nil {
		return sum, err
	}
	if sum.Runs, err = named(`SELECT run_id, count(*)::int FROM trace WHERE started_at >= $1 AND run_id <> '' GROUP BY 1 ORDER BY max(id) DESC LIMIT $2`, since, facets); err != nil {
		return sum, err
	}
	rows, err := rc.Tx().Query(rc, `
		SELECT m.minute,
		       count(t.id) FILTER (WHERE t.status = 'accepted')::int,
		       count(t.id) FILTER (WHERE t.status IN ('rejected', 'error'))::int,
		       count(t.id) FILTER (WHERE t.status = 'duplicate')::int
		FROM generate_series(date_trunc('minute', now()) - make_interval(mins => $1 - 1), date_trunc('minute', now()), interval '1 minute') AS m(minute)
		LEFT JOIN trace t ON date_trunc('minute', t.started_at) = m.minute
		GROUP BY m.minute ORDER BY m.minute`, windowMins)
	if err != nil {
		return sum, err
	}
	sum.Timeline, err = pgx.CollectRows(rows, pgx.RowToStructByPos[model.TraceBucket])
	return sum, err
}

func dbPrune(ctx context.Context, db *datastore.DB, keep int) (int64, error) {
	tag, err := db.Pool.Exec(ctx, `
		DELETE FROM trace WHERE id < (SELECT id FROM trace ORDER BY id DESC OFFSET $1 LIMIT 1)
		   OR id = (SELECT id FROM trace ORDER BY id DESC OFFSET $1 LIMIT 1)`, keep)
	return tag.RowsAffected(), err
}
