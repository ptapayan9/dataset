package fault_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ptapayan9/dataset/api/quality/fault"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

func TestFaultSummaryRoute(t *testing.T) {
	mock := &fault.MockService{Counts: []model.FaultCount{{Code: "MES-PLC-101", Count: 2}}}
	routes := fault.NewHandler(mock).Routes()
	if len(routes) != 1 || routes[0].Method != http.MethodGet || routes[0].Pattern != "/v1/faults/summary" || routes[0].Tx != route.TxRead {
		t.Fatalf("routes = %+v", routes)
	}
	rt := routes[0]
	rt.Tx = route.TxNone // no database in a handler test
	rec := httptest.NewRecorder()
	route.Wrap(rt, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/faults/summary", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `[{"code":"MES-PLC-101","count":2}]` {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
}
