package analytics_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ptapayan9/dataset/api/quality/analytics"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

func TestAnalyticsRoutes(t *testing.T) {
	h := analytics.NewHandler(&analytics.MockService{Jobs: map[string]model.JobAnalytics{"job_1": {JobID: "job_1"}}})
	mux := http.NewServeMux()
	for _, rt := range h.Routes() {
		rt.Tx = route.TxNone // no database in handler tests
		mux.Handle(rt.Method+" "+rt.Pattern, route.Wrap(rt, nil, slog.New(slog.NewTextHandler(io.Discard, nil))))
	}
	for path, want := range map[string]int{
		"/v1/analytics/shopfloor":       http.StatusOK,
		"/v1/analytics/service":         http.StatusOK,
		"/v1/analytics/jobs/job_1":      http.StatusOK,
		"/v1/analytics/jobs/job_absent": http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s: %d want %d", path, rec.Code, want)
		}
	}
}
