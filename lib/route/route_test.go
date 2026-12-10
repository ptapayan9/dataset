package route_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/lib/testdb"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func ok(rc *reqctx.Context) (any, error) { return map[string]string{"status": "ok"}, nil }

func TestRequestIDEchoed(t *testing.T) {
	h := route.Wrap(route.Route{Name: "health", Method: "GET", Pattern: "/healthz", Handler: ok}, nil, discard)
	valid := xid.New().String()
	for _, in := range []string{valid, "not-an-xid", ""} {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("X-Request-ID", in)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		got := rec.Header().Get("X-Request-ID")
		if _, err := xid.FromString(got); err != nil {
			t.Fatalf("in %q: %q is not an xid", in, got)
		}
		if in == valid && got != valid {
			t.Fatalf("valid id not echoed: %q", got)
		}
	}
}

func TestRequestLogHasRoute(t *testing.T) {
	var buf strings.Builder
	mux := http.NewServeMux()
	route.Mount(mux, nil, slog.New(slog.NewJSONHandler(&buf, nil)), nil, route.Routes{{Name: "health", Method: "GET", Pattern: "/healthz", Handler: ok}})
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if !strings.Contains(buf.String(), `"route":"GET /healthz"`) || !strings.Contains(buf.String(), `"msg":"request_completed"`) {
		t.Fatalf("log = %s", buf.String())
	}
}

func TestWrapReadTx(t *testing.T) {
	db := testdb.New(t, "route")
	var sawTx bool
	probe := func(rc *reqctx.Context) (any, error) { sawTx = rc.Tx() != nil; return "x", nil }
	for _, tc := range []struct {
		mode route.TxMode
		want bool
	}{{route.TxRead, true}, {route.TxNone, false}} {
		h := route.Wrap(route.Route{Method: "GET", Pattern: "/p", Handler: probe, Tx: tc.mode}, db, discard)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/p", nil))
		if sawTx != tc.want {
			t.Fatalf("mode %v: saw tx = %v", tc.mode, sawTx)
		}
	}
}

func TestWrapErrorMapping(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{errorhandler.New(errorhandler.CodeInvalidQuery, "bad"), http.StatusBadRequest, "MES-REQ-003"},
		{fmt.Errorf("x: %w", errorhandler.ErrNotFound), http.StatusNotFound, "MES-REQ-004"},
		{errors.New("boom"), http.StatusServiceUnavailable, "MES-DB-001"},
	}
	for _, tt := range tests {
		fail := func(*reqctx.Context) (any, error) { return nil, tt.err }
		rec := httptest.NewRecorder()
		route.Wrap(route.Route{Method: "GET", Pattern: "/e", Handler: fail}, nil, discard).
			ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/e", nil))
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if rec.Code != tt.status || body["code"] != tt.code || body["request_id"] == "" {
			t.Errorf("%v: status %d body %v", tt.err, rec.Code, body)
		}
	}
}

func TestWrapSuccessStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	route.Wrap(route.Route{Method: "POST", Pattern: "/c", Handler: ok, SuccessStatus: http.StatusCreated}, nil, discard).
		ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/c", nil))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestTypedHandler(t *testing.T) {
	type out struct {
		N int `json:"n"`
	}
	h := route.Typed(func(*reqctx.Context) (out, error) { return out{N: 7}, nil })
	v, err := h(nil)
	if err != nil || v.(out).N != 7 {
		t.Fatalf("v = %v err = %v", v, err)
	}
}

type fakeRecorder struct {
	routes            []string
	statuses          []int
	inFlight          float64
	bytesIn, bytesOut int64
}

func (f *fakeRecorder) ObserveRequest(route string, status int, _ time.Duration, in, out int64) {
	f.routes = append(f.routes, route)
	f.statuses = append(f.statuses, status)
	f.bytesIn += in
	f.bytesOut += out
}
func (f *fakeRecorder) InFlight(d float64) { f.inFlight += d }

func TestMountRecordsRequests(t *testing.T) {
	rec := &fakeRecorder{}
	mux := http.NewServeMux()
	fail := func(*reqctx.Context) (any, error) { return nil, errorhandler.New(errorhandler.CodeInvalidQuery, "bad") }
	route.Mount(mux, nil, discard, rec, route.Routes{
		{Method: "GET", Pattern: "/healthz", Handler: ok},
		{Method: "GET", Pattern: "/v1/orders/{job_id}", Handler: fail},
	})
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/orders/job_1", nil))
	if fmt.Sprint(rec.routes) != "[GET /healthz GET /v1/orders/{job_id}]" || fmt.Sprint(rec.statuses) != "[200 400]" {
		t.Fatalf("recorded %v %v", rec.routes, rec.statuses)
	}
	if rec.inFlight != 0 {
		t.Fatalf("in-flight = %v after requests finished", rec.inFlight)
	}
}

func TestClientCancelIsNotAServerError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	handler := func(rc *reqctx.Context) (any, error) {
		cancel() // the client goes away mid-request
		return nil, fmt.Errorf("query: %w", rc.Err())
	}
	rec := &fakeRecorder{}
	mux := http.NewServeMux()
	var logs strings.Builder
	route.Mount(mux, nil, slog.New(slog.NewJSONHandler(&logs, nil)), rec, route.Routes{{Method: "GET", Pattern: "/v1/cycles", Handler: handler}})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/cycles", nil).WithContext(ctx))
	if len(rec.statuses) != 1 || rec.statuses[0] != 499 {
		t.Fatalf("recorded status %v, want 499 (client closed request)", rec.statuses)
	}
	if strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Fatalf("client cancel logged as an error: %s", logs.String())
	}
}

func TestMountRecordsBytes(t *testing.T) {
	rec := &fakeRecorder{}
	mux := http.NewServeMux()
	echo := func(rc *reqctx.Context) (any, error) {
		b, err := io.ReadAll(rc.Request.Body)
		return map[string]int{"n": len(b)}, err
	}
	route.Mount(mux, nil, discard, rec, route.Routes{{Method: "POST", Pattern: "/v1/plc/events", Handler: echo}})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/plc/events", strings.NewReader(strings.Repeat("x", 1234)))
	req.ContentLength = -1 // chunked: bytes must be counted, not taken from the header
	mux.ServeHTTP(w, req)
	if rec.bytesIn != 1234 || rec.bytesOut != int64(w.Body.Len()) || rec.bytesOut == 0 {
		t.Fatalf("bytes in %d out %d (body %d)", rec.bytesIn, rec.bytesOut, w.Body.Len())
	}
}

func TestRunIDFromHeader(t *testing.T) {
	var got string
	h := route.Wrap(route.Route{Method: "POST", Pattern: "/v1/plc/events", Handler: func(rc *reqctx.Context) (any, error) {
		got = rc.RunID
		return "ok", nil
	}}, nil, discard)
	for in, want := range map[string]string{"run_579b9f5c3e34795c": "run_579b9f5c3e34795c", "bad id; drop table": "", strings.Repeat("a", 65): "", "": ""} {
		req := httptest.NewRequest(http.MethodPost, "/v1/plc/events", nil)
		req.Header.Set("X-Run-ID", in)
		h.ServeHTTP(httptest.NewRecorder(), req)
		if got != want {
			t.Errorf("X-Run-ID %q → %q, want %q", in, got, want)
		}
	}
}
