package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ptapayan9/dataset/internal/store"
)

func (f *fakeStore) CycleSummary(context.Context) (store.Summary, error) {
	return store.Summary{Total: 3, Passed: 2, Failed: 1}, f.err
}

func (f *fakeStore) ListCycles(_ context.Context, cf store.CycleFilter) (store.CyclePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastFilter = cf
	return store.CyclePage{Cycles: []store.Cycle{{CycleID: "cyc_1"}}}, f.err
}

func (f *fakeStore) GetOrder(_ context.Context, jobID string) (store.OrderView, error) {
	if jobID != "job_1" {
		return store.OrderView{}, fmt.Errorf("get order %s: %w", jobID, store.ErrNotFound)
	}
	return store.OrderView{JobID: jobID}, nil
}

func (f *fakeStore) FaultSummary(context.Context) ([]store.FaultCount, error) {
	return []store.FaultCount{{Code: "MES-PLC-101", Count: 2}}, f.err
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestReadEndpoints(t *testing.T) {
	f := &fakeStore{}
	h := newTestHandler(f, 1<<20)
	tests := []struct {
		path string
		want int
	}{
		{"/v1/cycles/summary", http.StatusOK},
		{"/v1/cycles?status=failed&machine_id=press_01&job_id=job_1&component_id=part_1-c01&limit=10&cursor=abc", http.StatusOK},
		{"/v1/cycles?limit=abc", http.StatusBadRequest},
		{"/v1/cycles?limit=501", http.StatusBadRequest},
		{"/v1/cycles?status=bogus", http.StatusBadRequest},
		{"/v1/orders/job_1", http.StatusOK},
		{"/v1/orders/job_404", http.StatusNotFound},
		{"/v1/faults/summary", http.StatusOK},
	}
	for _, tt := range tests {
		if rec := get(t, h, tt.path); rec.Code != tt.want {
			t.Errorf("%s: status %d want %d body %s", tt.path, rec.Code, tt.want, rec.Body)
		}
	}
	want := store.CycleFilter{Status: "failed", MachineID: "press_01", JobID: "job_1", ComponentID: "part_1-c01", Limit: 10, Cursor: "abc"}
	if f.lastFilter != want {
		t.Fatalf("filter = %+v", f.lastFilter)
	}
}

func TestReadSummaryJSON(t *testing.T) {
	rec := get(t, newTestHandler(&fakeStore{}, 1<<20), "/v1/cycles/summary")
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["total"] != 3.0 || out["passed"] != 2.0 {
		t.Fatalf("body = %v", out)
	}
}
