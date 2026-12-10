package order_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

func TestOrderRoute(t *testing.T) {
	h := order.NewHandler(&order.MockService{Orders: map[string]model.OrderView{"job_1": {JobID: "job_1"}}})
	mux := http.NewServeMux()
	for _, rt := range h.Routes() {
		if rt.Tx != route.TxRead {
			t.Fatalf("%s must be TxRead", rt.Pattern)
		}
		rt.Tx = route.TxNone // no database in handler tests
		mux.Handle(rt.Method+" "+rt.Pattern, route.Wrap(rt, nil, slog.New(slog.NewTextHandler(io.Discard, nil))))
	}
	for path, want := range map[string]int{"/v1/orders/job_1": http.StatusOK, "/v1/orders/job_404": http.StatusNotFound} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s: %d want %d body %s", path, rec.Code, want, rec.Body)
		}
	}
}
