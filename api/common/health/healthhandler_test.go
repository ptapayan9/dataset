package health_test

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ptapayan9/dataset/api/common/health"
	"github.com/ptapayan9/dataset/lib/route"
)

func TestHealthRoutes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		path string
		want int
	}{
		{nil, "/healthz", http.StatusOK},
		{errors.New("down"), "/healthz", http.StatusOK},
		{nil, "/readyz", http.StatusOK},
		{errors.New("down"), "/readyz", http.StatusServiceUnavailable},
	} {
		mux := http.NewServeMux()
		for _, rt := range health.NewHandler(&health.MockService{Err: tc.err}).Routes() {
			if rt.Tx != route.TxNone {
				t.Fatalf("%s must be TxNone", rt.Pattern)
			}
			mux.Handle(rt.Method+" "+rt.Pattern, route.Wrap(rt, nil, slog.New(slog.NewTextHandler(io.Discard, nil))))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("%s with err=%v: %d want %d", tc.path, tc.err, rec.Code, tc.want)
		}
	}
}
