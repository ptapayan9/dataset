package benchmark_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/api/common/benchmark"
	"github.com/ptapayan9/dataset/api/design/actor"
	"github.com/ptapayan9/dataset/api/design/customer"
	"github.com/ptapayan9/dataset/api/design/event"
	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/api/execution/plcevent"
	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/api/quality/fault"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/metrics"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/lib/testdb"
	"github.com/ptapayan9/dataset/model"
)

// scratchTarget wires a real ingest stack on its own schema, as cmd/server does.
func scratchTarget(t *testing.T) benchmark.Target {
	t.Helper()
	scratch := testdb.New(t, "bench_scratch")
	events, err := event.NewService(context.Background(), scratch)
	if err != nil {
		t.Fatal(err)
	}
	parts := part.NewService()
	ingest := plcevent.NewService(scratch, events, customer.NewService(), parts, actor.NewService(), order.NewService(),
		cycle.NewService(parts, model.Window{Min: 5 * time.Minute, Max: 15 * time.Minute}), fault.NewService(scratch), nil, nil)
	mux := http.NewServeMux()
	route.Mount(mux, scratch, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, plcevent.NewHandler(ingest, 10<<20).Routes())
	return benchmark.Target{
		Handler: mux,
		Reset:   func(ctx context.Context) error { return benchmark.ResetScratch(ctx, scratch) },
		Parse: func(line []byte) error {
			_, _, err := plcevent.Parse(line, events.Registry())
			return err
		},
	}
}

func rc() *reqctx.Context { return reqctx.New(context.Background(), "r", nil, nil) }

func TestRunAgainstScratchSchema(t *testing.T) {
	main := testdb.New(t, "bench_main")
	s := benchmark.NewService(main, metrics.New(time.Now()), scratchTarget(t))
	run, err := s.Run(rc(), model.BenchmarkParams{Lines: 400, Concurrency: 4, BatchSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if run.Lines != 400 || run.Requests != 8 || run.Errors != 0 || run.Accepted != 400 || run.Rejected != 0 {
		t.Fatalf("run = %+v", run)
	}
	if run.LinesPerSecond <= 0 || run.MBPerSecond <= 0 || run.BytesSent <= 0 || run.LatencyMs.P50 <= 0 || run.ParseUsPerLine <= 0 {
		t.Fatalf("measurements = %+v", run)
	}
	// A second run resets the scratch schema first, so it is not all duplicates.
	again, err := s.Run(rc(), model.BenchmarkParams{Lines: 400, Concurrency: 2, BatchSize: 100})
	if err != nil || again.Accepted != 400 {
		t.Fatalf("second run = %+v err=%v", again, err)
	}
	runs, err := runsInTx(t, main, s)
	if err != nil || len(runs) != 2 || runs[0].ID != again.ID {
		t.Fatalf("history = %+v err=%v (want newest first)", runs, err)
	}
	var real int
	if err := main.Pool.QueryRow(context.Background(), `SELECT count(*) FROM manufacturing_order_event`).Scan(&real); err != nil || real != 0 {
		t.Fatalf("benchmark wrote %d rows to the real schema (err %v)", real, err)
	}
}

func runsInTx(t *testing.T, db *datastore.DB, s benchmark.Service) ([]model.BenchmarkRun, error) {
	t.Helper()
	var out []model.BenchmarkRun
	err := db.InTx(context.Background(), readOnly, func(tx pgxTx) error {
		var err error
		out, err = s.Runs(rc().WithTx(tx))
		return err
	})
	return out, err
}

func TestRunValidatesParams(t *testing.T) {
	s := benchmark.NewService(testdb.New(t, "bench_main"), nil, benchmark.Target{})
	for _, p := range []model.BenchmarkParams{
		{Lines: 10, Concurrency: 4, BatchSize: 50},      // too few lines
		{Lines: 1000, Concurrency: 0, BatchSize: 50},    // no workers
		{Lines: 1000, Concurrency: 4, BatchSize: 5000},  // batch too big
		{Lines: 900000, Concurrency: 4, BatchSize: 100}, // too many lines
	} {
		_, err := s.Run(rc(), p)
		var e *errorhandler.Error
		if !errors.As(err, &e) || e.Code != errorhandler.CodeInvalidQuery {
			t.Errorf("%+v: err = %v, want invalid query", p, err)
		}
	}
}

func TestOneRunAtATime(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		_, _ = io.WriteString(w, `{"request_id":"x","accepted":0,"duplicates":0,"soft_faults":0,"rejected":[]}`) // test double
	})
	target := benchmark.Target{Handler: slow, Reset: func(context.Context) error { return nil }, Parse: func([]byte) error { return nil }}
	s := benchmark.NewService(testdb.New(t, "bench_main"), nil, target)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = s.Run(rc(), model.BenchmarkParams{Lines: 100, Concurrency: 1, BatchSize: 100}) // released below
	}()
	<-started
	_, err := s.Run(rc(), model.BenchmarkParams{Lines: 100, Concurrency: 1, BatchSize: 100})
	close(release)
	wg.Wait()
	var e *errorhandler.Error
	if !errors.As(err, &e) || e.Code != errorhandler.CodeConflict {
		t.Fatalf("second concurrent run: err = %v, want conflict", err)
	}
}

func TestLiveAddsPoolAndRuntime(t *testing.T) {
	s := benchmark.NewService(testdb.New(t, "bench_main"), metrics.New(time.Now()), benchmark.Target{})
	live := s.Live(rc())
	if live.DB.MaxConns == 0 || live.Runtime.Goroutines == 0 || live.Runtime.HeapMB <= 0 {
		t.Fatalf("live = %+v", live)
	}
}

// small aliases keep the helper readable
type pgxTx = pgx.Tx

var readOnly = pgx.TxOptions{AccessMode: pgx.ReadOnly}
