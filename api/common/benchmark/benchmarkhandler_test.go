package benchmark_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ptapayan9/dataset/api/common/benchmark"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

func serve(t *testing.T, m *benchmark.MockService, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	for _, rt := range benchmark.NewHandler(m).Routes() {
		rt.Tx = route.TxNone // no database in handler tests
		mux.Handle(rt.Method+" "+rt.Pattern, route.Wrap(rt, nil, slog.New(slog.NewTextHandler(io.Discard, nil))))
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestBenchmarkRoutes(t *testing.T) {
	m := &benchmark.MockService{History: []model.BenchmarkRun{}}
	if rec := serve(t, m, http.MethodGet, "/v1/benchmark/live", ""); rec.Code != http.StatusOK {
		t.Fatalf("live: %d", rec.Code)
	}
	if rec := serve(t, m, http.MethodGet, "/v1/benchmark/runs", ""); rec.Code != http.StatusOK {
		t.Fatalf("runs: %d", rec.Code)
	}
	if rec := serve(t, m, http.MethodPost, "/v1/benchmark/runs", ""); rec.Code != http.StatusCreated {
		t.Fatalf("run with defaults: %d %s", rec.Code, rec.Body)
	}
	if m.LastParams != (model.BenchmarkParams{Lines: 10000, Concurrency: 8, BatchSize: 100}) {
		t.Fatalf("defaults = %+v", m.LastParams)
	}
	serve(t, m, http.MethodPost, "/v1/benchmark/runs", `{"lines":2000,"concurrency":16}`)
	if m.LastParams != (model.BenchmarkParams{Lines: 2000, Concurrency: 16, BatchSize: 100}) {
		t.Fatalf("partial params = %+v", m.LastParams)
	}
	if rec := serve(t, m, http.MethodPost, "/v1/benchmark/runs", `{"lines":`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json: %d", rec.Code)
	}
}

func TestBenchmarkRouteTx(t *testing.T) {
	want := map[string]route.TxMode{
		"GET /v1/benchmark/live": route.TxNone, "POST /v1/benchmark/runs": route.TxNone, "GET /v1/benchmark/runs": route.TxRead,
	}
	for _, rt := range benchmark.NewHandler(&benchmark.MockService{}).Routes() {
		if mode, ok := want[rt.Method+" "+rt.Pattern]; !ok || mode != rt.Tx {
			t.Errorf("%s %s: tx %v", rt.Method, rt.Pattern, rt.Tx)
		}
	}
}
