package tracing_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/api/common/tracing"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"
	libtracing "github.com/ptapayan9/dataset/lib/tracing"
	"github.com/ptapayan9/dataset/model"
)

func mk(status, code, job, xid, run string, at time.Time) model.Trace {
	b := libtracing.Start(at)
	_ = b.Span("parse", func() error { return nil })
	t := b.Trace()
	t.RequestID, t.RunID, t.XID, t.JobID, t.PartID, t.MachineID, t.Line = "req_1", run, xid, job, "part_1", "press_01", 1
	t.Payload = `{"xid":"` + xid + "\x00" + `"}` // NUL must be storable
	return b.Finish(status, code, "msg "+code)
}

func read[T any](t *testing.T, db *datastore.DB, fn func(rc *reqctx.Context) (T, error)) (T, error) {
	t.Helper()
	var out T
	err := db.InTx(context.Background(), pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		out, err = fn(reqctx.New(context.Background(), "r", nil, nil).WithTx(tx))
		return err
	})
	return out, err
}

func seed(t *testing.T) (*datastore.DB, tracing.Service) {
	t.Helper()
	db := testdb.New(t, "tracing")
	s := tracing.NewService(db)
	now := time.Now()
	err := s.Write(context.Background(), []model.Trace{
		mk("accepted", "", "job_1", "evt_1", "run_a", now.Add(-3*time.Minute)),
		mk("rejected", "MES-PLC-010", "job_1", "flt_0001_010", "run_a", now.Add(-2*time.Minute)),
		mk("rejected", "MES-PLC-010", "job_2", "flt_0002_010", "run_b", now.Add(-time.Minute)),
		mk("duplicate", "", "job_2", "evt_1", "run_b", now),
	})
	if err != nil {
		t.Fatal(err)
	}
	return db, s
}

func TestListFilters(t *testing.T) {
	db, s := seed(t)
	list := func(f model.TraceFilter) model.TracePage {
		p, err := read(t, db, func(rc *reqctx.Context) (model.TracePage, error) { return s.List(rc, f) })
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := list(model.TraceFilter{}); len(p.Traces) != 4 || p.Traces[0].Status != "duplicate" {
		t.Fatalf("all (newest first) = %+v", p.Traces)
	}
	if p := list(model.TraceFilter{Code: "MES-PLC-010"}); len(p.Traces) != 2 {
		t.Fatalf("by code = %d", len(p.Traces))
	}
	if p := list(model.TraceFilter{Status: "rejected", JobID: "job_2"}); len(p.Traces) != 1 || p.Traces[0].XID != "flt_0002_010" {
		t.Fatalf("by status+job = %+v", p.Traces)
	}
	if p := list(model.TraceFilter{Query: "flt_"}); len(p.Traces) != 2 {
		t.Fatalf("free text prefix = %d", len(p.Traces))
	}
	if p := list(model.TraceFilter{Query: "job_1"}); len(p.Traces) != 2 {
		t.Fatalf("free text job = %d", len(p.Traces))
	}
	if p := list(model.TraceFilter{RunID: "run_a"}); len(p.Traces) != 2 {
		t.Fatalf("by run = %d", len(p.Traces))
	}
	first := list(model.TraceFilter{Limit: 3})
	rest := list(model.TraceFilter{Limit: 3, Cursor: first.NextCursor})
	if len(first.Traces) != 3 || first.NextCursor == "" || len(rest.Traces) != 1 || rest.NextCursor != "" {
		t.Fatalf("paging %d/%q then %d/%q", len(first.Traces), first.NextCursor, len(rest.Traces), rest.NextCursor)
	}
	if first.Traces[0].Payload != "" || first.Traces[0].Spans != nil {
		t.Fatal("list rows must not carry payload or spans")
	}
}

func TestGet(t *testing.T) {
	db, s := seed(t)
	page, _ := read(t, db, func(rc *reqctx.Context) (model.TracePage, error) {
		return s.List(rc, model.TraceFilter{Code: "MES-PLC-010", Limit: 1})
	})
	got, err := read(t, db, func(rc *reqctx.Context) (model.Trace, error) { return s.Get(rc, page.Traces[0].ID) })
	if err != nil || len(got.Spans) != 1 || got.Spans[0].Name != "parse" || got.Payload == "" || got.Message != "msg MES-PLC-010" {
		t.Fatalf("trace = %+v err=%v", got, err)
	}
	_, err = read(t, db, func(rc *reqctx.Context) (model.Trace, error) { return s.Get(rc, "nope") })
	if !errors.Is(err, errorhandler.ErrNotFound) {
		t.Fatalf("missing trace: %v", err)
	}
}

func TestSummary(t *testing.T) {
	db, s := seed(t)
	sum, err := read(t, db, func(rc *reqctx.Context) (model.TraceSummary, error) { return s.Summary(rc, 60) })
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 4 || len(sum.ByCode) != 1 || sum.ByCode[0].Name != "MES-PLC-010" || sum.ByCode[0].Count != 2 {
		t.Fatalf("summary = %+v", sum)
	}
	if len(sum.Timeline) != 60 {
		t.Fatalf("timeline buckets = %d, want 60 (one per minute)", len(sum.Timeline))
	}
	problems := 0
	for _, b := range sum.Timeline {
		problems += b.Problems
	}
	if problems != 2 || len(sum.Runs) != 2 {
		t.Fatalf("problems %d runs %+v", problems, sum.Runs)
	}
}

func TestPruneKeepsNewest(t *testing.T) {
	db, s := seed(t)
	n, err := s.Prune(context.Background(), 2)
	if err != nil || n != 2 {
		t.Fatalf("pruned %d err %v", n, err)
	}
	page, _ := read(t, db, func(rc *reqctx.Context) (model.TracePage, error) { return s.List(rc, model.TraceFilter{}) })
	if len(page.Traces) != 2 || page.Traces[0].Status != "duplicate" {
		t.Fatalf("after prune = %+v", page.Traces)
	}
}
