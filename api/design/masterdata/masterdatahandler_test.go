package masterdata_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ptapayan9/dataset/api/design/masterdata"
	"github.com/ptapayan9/dataset/lib/route"
)

func TestMasterRoute(t *testing.T) {
	m := &masterdata.MockService{}
	routes := masterdata.NewHandler(m).Routes()
	if len(routes) != 1 || routes[0].Method != http.MethodPost || routes[0].Pattern != "/v1/master" || routes[0].Tx != route.TxNone {
		t.Fatalf("routes = %+v", routes)
	}
	h := route.Wrap(routes[0], nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for body, want := range map[string]int{
		`{"customers":["c"],"parts":[{"part_id":"p","material":"m","components":["p-c01"]}]}`: http.StatusOK,
		`{"customers":`:              http.StatusBadRequest,
		`{"parts":[{"part_id":""}]}`: http.StatusBadRequest,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/master", strings.NewReader(body)))
		if rec.Code != want {
			t.Errorf("%s: %d want %d (%s)", body, rec.Code, want, rec.Body)
		}
	}
	if len(m.Loaded.Parts) != 1 || m.Loaded.Parts[0].Components[0] != "p-c01" {
		t.Fatalf("loaded = %+v", m.Loaded)
	}
}
