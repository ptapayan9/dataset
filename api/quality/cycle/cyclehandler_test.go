package cycle_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

func serve(t *testing.T, h *cycle.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	for _, rt := range h.Routes() {
		if rt.Tx != route.TxRead {
			t.Fatalf("%s %s must be TxRead", rt.Method, rt.Pattern)
		}
		rt.Tx = route.TxNone // no database in handler tests
		mux.Handle(rt.Method+" "+rt.Pattern, route.Wrap(rt, nil, slog.New(slog.NewTextHandler(io.Discard, nil))))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestCycleRoutes(t *testing.T) {
	mock := &cycle.MockService{}
	h := cycle.NewHandler(mock)
	tests := []struct {
		path string
		want int
	}{
		{"/v1/cycles/summary", http.StatusOK},
		{"/v1/cycles?status=failed&machine_id=press_01&job_id=job_1&component_id=part_1-c01&limit=10&cursor=abc", http.StatusOK},
		{"/v1/cycles?limit=abc", http.StatusBadRequest},
		{"/v1/cycles?limit=501", http.StatusBadRequest},
		{"/v1/cycles?status=bogus", http.StatusBadRequest},
	}
	for _, tt := range tests {
		if rec := serve(t, h, tt.path); rec.Code != tt.want {
			t.Errorf("%s: %d want %d body %s", tt.path, rec.Code, tt.want, rec.Body)
		}
	}
	want := model.CycleFilter{Status: "failed", MachineID: "press_01", JobID: "job_1", ComponentID: "part_1-c01", Limit: 10, Cursor: "abc"}
	if mock.LastFilter != want {
		t.Fatalf("filter = %+v", mock.LastFilter)
	}
}
