// Package api is the HTTP transport: PLC ingest and the read API for the page.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/internal/plc"
	"github.com/ptapayan9/dataset/internal/store"
)

const requestIDHeader = "X-Request-ID"

// Ingester is what the API needs from persistence: ingest plus the read queries.
type Ingester interface {
	IngestLine(ctx context.Context, requestID string, e plc.Event, faults []plc.Fault) (store.LineResult, error)
	RecordRejected(ctx context.Context, requestID, sourceID string, code plc.Code, detail string, raw []byte) error
	Ping(ctx context.Context) error
	CycleSummary(ctx context.Context) (store.Summary, error)
	ListCycles(ctx context.Context, f store.CycleFilter) (store.CyclePage, error)
	GetOrder(ctx context.Context, jobID string) (store.OrderView, error)
	FaultSummary(ctx context.Context) ([]store.FaultCount, error)
}

type server struct {
	st      Ingester
	reg     plc.Registry
	log     *slog.Logger
	maxBody int64
}

// New returns the service's HTTP handler.
func New(st Ingester, reg plc.Registry, log *slog.Logger, maxBody int64) http.Handler {
	s := &server{st: st, reg: reg, log: log, maxBody: maxBody}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/plc/events", s.handleIngest)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("GET /v1/cycles/summary", s.handleCycleSummary)
	mux.HandleFunc("GET /v1/cycles", s.handleListCycles)
	mux.HandleFunc("GET /v1/orders/{job_id}", s.handleGetOrder)
	mux.HandleFunc("GET /v1/faults/summary", s.handleFaultSummary)
	return s.withRequestContext(mux)
}

func (s *server) handleReady(w http.ResponseWriter, r *http.Request) {
	if err := s.st.Ping(r.Context()); err != nil {
		s.logger(r.Context()).WarnContext(r.Context(), "readiness_failed", slog.Any("error", err))
		writeError(w, r, plc.CodeDBUnavailable, "database unreachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

type ctxKey int

const (
	requestIDKey ctxKey = iota
	loggerKey
)

func requestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

func (s *server) logger(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey).(*slog.Logger); ok {
		return l
	}
	return s.log
}

// statusRecorder captures what the handler wrote, for the request log.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

// withRequestContext assigns the request id (a client-supplied XID is kept,
// anything else is replaced), attaches a request-scoped logger and logs the
// completed request.
func (s *server) withRequestContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := r.Header.Get(requestIDHeader)
		if _, err := xid.FromString(id); err != nil {
			id = xid.New().String()
		}
		log := s.log.With(slog.String("request_id", id))
		ctx := context.WithValue(context.WithValue(r.Context(), requestIDKey, id), loggerKey, log)
		w.Header().Set(requestIDHeader, id)

		rec := &statusRecorder{ResponseWriter: w}
		req := r.WithContext(ctx)
		next.ServeHTTP(rec, req) // the mux sets req.Pattern

		log.InfoContext(ctx, "request_completed",
			slog.String("method", r.Method),
			slog.String("route", req.Pattern),
			slog.Int("status", rec.status),
			slog.Int64("size_bytes", r.ContentLength),
			slog.Int("response_bytes", rec.bytes),
			slog.Int64("duration_ms", time.Since(start).Milliseconds()),
		)
	})
}
