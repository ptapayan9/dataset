// Command server runs the MES PLC ingest service.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	libtracing "github.com/ptapayan9/dataset/lib/tracing"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/ptapayan9/dataset/api/common/benchmark"
	"github.com/ptapayan9/dataset/api/common/health"
	"github.com/ptapayan9/dataset/api/common/tracing"
	"github.com/ptapayan9/dataset/api/design/actor"
	"github.com/ptapayan9/dataset/api/design/customer"
	"github.com/ptapayan9/dataset/api/design/event"
	"github.com/ptapayan9/dataset/api/design/masterdata"
	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/api/execution/plcevent"
	"github.com/ptapayan9/dataset/api/quality/analytics"
	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/api/quality/fault"
	"github.com/ptapayan9/dataset/cmd/server/routes"
	"github.com/ptapayan9/dataset/db"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/metrics"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

const (
	startupTimeout    = 30 * time.Second
	shutdownTimeout   = 15 * time.Second
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 60 * time.Second
	// metricsSampleEvery is how often rolling rates are sampled.
	metricsSampleEvery = 5 * time.Second
	// Trace recording: queue size, rows per COPY, max delay, prune cadence.
	traceBuffer     = 50_000
	traceBatch      = 500
	traceFlushEvery = 500 * time.Millisecond
	tracePruneEvery = time.Minute
)

// @title			MES PLC ingest
// @version		1
// @description	PLC event ingest, order state and cycle observability.
// @BasePath		/
func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server_failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	ds, err := datastore.Open(startCtx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return err
	}
	defer ds.Close()
	sqlDB := ds.SQL()
	err = db.Up(startCtx, sqlDB)
	sqlDB.Close()
	if err != nil {
		return err
	}

	m := metrics.New(time.Now())
	go sampleMetrics(ctx, m)
	traces := tracing.NewService(ds)
	recorder := libtracing.NewRecorder(traces, libtracing.Options{Buffer: traceBuffer, BatchSize: traceBatch, FlushEvery: traceFlushEvery}, log)
	recCtx, stopRecorder := context.WithCancel(ctx)
	recorderDone := make(chan struct{})
	go func() { recorder.Run(recCtx); close(recorderDone) }()
	defer func() { stopRecorder(); <-recorderDone }() // however we exit, the last traces are written first
	go pruneTraces(ctx, traces, cfg.TraceKeep, log)
	deps, err := wire(startCtx, ds, cfg, m, recorder, traces)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	route.Mount(mux, ds, log, m, routes.All(routes.Registered(deps))...)
	mux.Handle("GET /metrics", promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{}))
	if cfg.WebDir != "" {
		mux.Handle("GET /", http.FileServer(http.Dir(cfg.WebDir)))
	}
	if cfg.IngestToken == "" {
		log.Warn("ingest_token_unset", slog.String("detail", "writes are open; set MES_INGEST_TOKEN before exposing the service"))
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           route.RequireToken(cfg.IngestToken, mux),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("server_started", slog.String("addr", cfg.HTTPAddr))
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen: %w", err)
		}
	case <-ctx.Done():
		log.Info("server_stopping")
		shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
	}
	return nil
}

// pruneTraces keeps only the newest traces, checking every tracePruneEvery.
func pruneTraces(ctx context.Context, traces tracing.Service, keep int64, log *slog.Logger) {
	t := time.NewTicker(tracePruneEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := traces.Prune(ctx, int(keep)); err != nil {
				log.WarnContext(ctx, "trace_prune_failed", slog.Any("error", err))
			} else if n > 0 {
				log.InfoContext(ctx, "traces_pruned", slog.Int64("count", n))
			}
		}
	}
}

// sampleMetrics feeds the rolling requests/s and events/s until ctx ends.
func sampleMetrics(ctx context.Context, m *metrics.Metrics) {
	t := time.NewTicker(metricsSampleEvery)
	defer t.Stop()
	m.Sample(time.Now())
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			m.Sample(now)
		}
	}
}

// wire builds every service with its dependencies, then the handlers.
func wire(ctx context.Context, ds *datastore.DB, cfg Config, m *metrics.Metrics, rec *libtracing.Recorder, traces tracing.Service) (routes.Deps, error) {
	events, err := event.NewService(ctx, ds)
	if err != nil {
		return routes.Deps{}, err
	}
	parts := part.NewService()
	faults := fault.NewService(ds)
	orders := order.NewService()
	cycles := cycle.NewService(parts, model.Window{Min: cfg.CycleMin, Max: cfg.CycleMax})
	ingest := plcevent.NewService(ds, events, customer.NewService(), parts, actor.NewService(), orders, cycles, faults, m, rec)
	target, err := benchTarget(ctx, cfg)
	if err != nil {
		return routes.Deps{}, err
	}
	return routes.Deps{
		Health:     health.NewHandler(health.NewService(ds)),
		PLCEvent:   plcevent.NewHandler(ingest, cfg.MaxBodyBytes),
		Order:      order.NewHandler(orders),
		Cycle:      cycle.NewHandler(cycles),
		Fault:      fault.NewHandler(faults),
		Analytics:  analytics.NewHandler(analytics.NewService(m)),
		Benchmark:  benchmark.NewHandler(benchmark.NewService(ds, m, target)),
		MasterData: masterdata.NewHandler(masterdata.NewService(ds, customer.NewService(), parts)),
		Tracing:    tracing.NewHandler(traces),
		// scaffold:deps-wire
	}, nil
}

// benchSchema is where capacity tests write; it is emptied before every run.
const benchSchema = "mes_bench"

// benchTarget wires a second, isolated ingest stack on the scratch schema for
// capacity tests. It records no metrics and logs nothing, so a test run never
// pollutes the live numbers or the logs.
func benchTarget(ctx context.Context, cfg Config) (benchmark.Target, error) {
	scratch, err := datastore.OpenSchema(ctx, cfg.DatabaseURL, benchSchema, cfg.DBMaxConns)
	if err != nil {
		return benchmark.Target{}, err
	}
	sqlDB := scratch.SQL()
	err = db.Up(ctx, sqlDB)
	sqlDB.Close()
	if err != nil {
		return benchmark.Target{}, fmt.Errorf("bench schema: %w", err)
	}
	events, err := event.NewService(ctx, scratch)
	if err != nil {
		return benchmark.Target{}, err
	}
	parts := part.NewService()
	ingest := plcevent.NewService(scratch, events, customer.NewService(), parts, actor.NewService(), order.NewService(),
		cycle.NewService(parts, model.Window{Min: cfg.CycleMin, Max: cfg.CycleMax}), fault.NewService(scratch), nil, nil)
	mux := http.NewServeMux()
	route.Mount(mux, scratch, slog.New(slog.DiscardHandler), nil, plcevent.NewHandler(ingest, cfg.MaxBodyBytes).Routes())
	reg := events.Registry()
	return benchmark.Target{
		Handler: mux,
		Reset:   func(ctx context.Context) error { return benchmark.ResetScratch(ctx, scratch) },
		Parse: func(line []byte) error {
			_, _, err := plcevent.Parse(line, reg)
			return err
		},
	}, nil
}
