package tracing_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ptapayan9/dataset/api/common/tracing"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

func TestTraceRoutes(t *testing.T) {
	m := &tracing.MockService{Traces: map[string]model.Trace{"t1": {ID: "t1"}}}
	mux := http.NewServeMux()
	for _, rt := range tracing.NewHandler(m).Routes() {
		if rt.Tx != route.TxRead {
			t.Fatalf("%s must be TxRead", rt.Pattern)
		}
		rt.Tx = route.TxNone // no database in handler tests
		mux.Handle(rt.Method+" "+rt.Pattern, route.Wrap(rt, nil, slog.New(slog.NewTextHandler(io.Discard, nil))))
	}
	for path, want := range map[string]int{
		"/v1/traces?status=rejected&code=MES-PLC-010&job_id=j&cycle_id=c&part_id=p&machine_id=m&xid=x&request_id=r&run_id=run&q=flt_&limit=50&cursor=z": 200,
		"/v1/traces?status=weird":       400,
		"/v1/traces?limit=0":            400,
		"/v1/traces/summary?minutes=30": 200,
		"/v1/traces/summary?minutes=x":  400,
		"/v1/traces/t1":                 200,
		"/v1/traces/missing":            404,
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s: %d want %d", path, rec.Code, want)
		}
	}
	want := model.TraceFilter{Status: "rejected", Code: "MES-PLC-010", JobID: "j", CycleID: "c", PartID: "p", MachineID: "m",
		XID: "x", RequestID: "r", RunID: "run", Query: "flt_", Limit: 50, Cursor: "z"}
	if m.LastFilter != want || m.LastWindow != 30 {
		t.Fatalf("filter %+v window %d", m.LastFilter, m.LastWindow)
	}
}
