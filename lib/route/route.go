// Package route defines routes and Wrap, which turns a route into an
// http.Handler: request id, logging, the per-request transaction, and error
// mapping, so handlers stay thin.
package route

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/response"
)

const (
	requestIDHeader = "X-Request-ID"
	runIDHeader     = "X-Run-ID"
)

// validRunID bounds client-supplied run ids (they are stored and filtered on).
var validRunID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// statusClientClosedRequest marks requests the client abandoned (nginx's 499):
// not a server failure, so it never counts toward the 5xx error rate.
const statusClientClosedRequest = 499

// TxMode says whether Wrap opens a transaction for the request.
type TxMode int

const (
	// TxNone: the handler manages its own transactions (ingest: one per line).
	TxNone TxMode = iota
	// TxRead: one read-only transaction for the whole request.
	TxRead
)

// HandlerFunc parses the request, calls a service and returns the response
// value (written as JSON) or an error (mapped by errorhandler).
type HandlerFunc func(rc *reqctx.Context) (any, error)

// Typed adapts a handler with a concrete response type. Handlers declare what
// they return (and swag reads it from their annotations); Wrap still sees any.
func Typed[T any](fn func(rc *reqctx.Context) (T, error)) HandlerFunc {
	return func(rc *reqctx.Context) (any, error) { return fn(rc) }
}

// Route is one endpoint.
type Route struct {
	Name          string
	Method        string
	Pattern       string
	Handler       HandlerFunc
	SuccessStatus int // defaults to 200
	Tx            TxMode
}

// Routes is what an entity package's handler exposes.
type Routes []Route

// Recorder receives request metrics (lib/metrics implements it).
type Recorder interface {
	ObserveRequest(route string, status int, d time.Duration, bytesIn, bytesOut int64)
	InFlight(delta float64)
}

// Mount registers every route on mux, wrapped and, when rec is set, measured.
func Mount(mux *http.ServeMux, db *datastore.DB, log *slog.Logger, rec Recorder, rs ...Routes) {
	for _, routes := range rs {
		for _, rt := range routes {
			pattern := rt.Method + " " + rt.Pattern
			h := Wrap(rt, db, log)
			if rec != nil {
				h = measure(rec, pattern, h)
			}
			mux.Handle(pattern, h)
		}
	}
}

// measure records latency and status per route pattern (bounded labels).
func measure(rec Recorder, pattern string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec.InFlight(1)
		defer rec.InFlight(-1)
		body := &countingReader{ReadCloser: r.Body}
		r.Body = body
		sr := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(sr, r)
		if sr.status == 0 {
			sr.status = http.StatusOK
		}
		rec.ObserveRequest(pattern, sr.status, time.Since(start), body.n, int64(sr.bytes))
	})
}

// countingReader counts request body bytes actually read (Content-Length may be absent).
type countingReader struct {
	io.ReadCloser
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	c.n += int64(n)
	return n, err
}

// Wrap adapts a Route to http.Handler.
func Wrap(rt Route, db *datastore.DB, log *slog.Logger) http.Handler {
	status := rt.SuccessStatus
	if status == 0 {
		status = http.StatusOK
	}
	pattern := rt.Method + " " + rt.Pattern
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := r.Header.Get(requestIDHeader)
		if _, err := xid.FromString(id); err != nil {
			id = xid.New().String()
		}
		w.Header().Set(requestIDHeader, id)
		reqLog := log.With(slog.String("request_id", id))
		rc := reqctx.New(r.Context(), id, reqLog, r)
		if run := r.Header.Get(runIDHeader); validRunID.MatchString(run) {
			rc.RunID = run
		}
		rec := &statusRecorder{ResponseWriter: w}

		var (
			out any
			err error
		)
		if rt.Tx == TxRead {
			err = db.InTx(rc, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
				var herr error
				out, herr = rt.Handler(rc.WithTx(tx))
				return herr
			})
		} else {
			out, err = rt.Handler(rc)
		}

		switch {
		case err != nil && errors.Is(err, context.Canceled) && r.Context().Err() != nil:
			reqLog.InfoContext(rc, "request_canceled_by_client")
			rec.WriteHeader(statusClientClosedRequest)
		case err != nil:
			code, msg := errorhandler.Classify(err)
			if errorhandler.Status(code) >= http.StatusInternalServerError {
				reqLog.ErrorContext(rc, "request_failed", slog.String("code", string(code)), slog.Any("error", err))
			}
			response.WriteError(rec, id, code, msg)
		default:
			response.WriteJSON(rec, status, out)
		}

		reqLog.InfoContext(rc, "request_completed",
			slog.String("method", r.Method),
			slog.String("route", pattern),
			slog.Int("status", rec.status),
			slog.Int64("size_bytes", r.ContentLength),
			slog.Int("response_bytes", rec.bytes),
			slog.Int64("duration_ms", time.Since(start).Milliseconds()),
		)
	})
}

// statusRecorder captures what was written, for the request log.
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
