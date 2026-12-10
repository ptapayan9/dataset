package plcevent_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ptapayan9/dataset/api/execution/plcevent"
	"github.com/ptapayan9/dataset/lib/route"
)

func post(t *testing.T, mock *plcevent.MockService, maxBody int64, contentType, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	routes := plcevent.NewHandler(mock, maxBody).Routes()
	if len(routes) != 1 || routes[0].Method != http.MethodPost || routes[0].Pattern != "/v1/plc/events" || routes[0].Tx != route.TxNone {
		t.Fatalf("routes = %+v", routes)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/plc/events", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	route.Wrap(routes[0], nil, slog.New(slog.NewTextHandler(io.Discard, nil))).ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response not JSON: %q", rec.Body.String())
	}
	return rec, out
}

func TestHandlerPassesBodyAndMode(t *testing.T) {
	for ct, wantNDJSON := range map[string]bool{"application/json": false, "application/x-ndjson": true, "application/x-ndjson; charset=utf-8": true} {
		mock := &plcevent.MockService{}
		rec, _ := post(t, mock, 1<<20, ct, `{"xid":"a"}`)
		if rec.Code != http.StatusOK || mock.Calls != 1 || mock.LastNDJSON != wantNDJSON || string(mock.LastBody) != `{"xid":"a"}` {
			t.Errorf("%s: status %d calls %d ndjson %v", ct, rec.Code, mock.Calls, mock.LastNDJSON)
		}
	}
}

func TestHandlerBodyTooLarge(t *testing.T) {
	mock := &plcevent.MockService{}
	rec, out := post(t, mock, 100, "application/x-ndjson", strings.Repeat("x", 200))
	if rec.Code != http.StatusRequestEntityTooLarge || out["code"] != "MES-REQ-001" || mock.Calls != 0 {
		t.Fatalf("status %d body %v calls %d", rec.Code, out, mock.Calls)
	}
}

func TestHandlerUnsupportedContentType(t *testing.T) {
	rec, out := post(t, &plcevent.MockService{}, 1<<20, "text/plain", "{}")
	if rec.Code != http.StatusUnsupportedMediaType || out["code"] != "MES-REQ-002" {
		t.Fatalf("status %d body %v", rec.Code, out)
	}
}

func TestHandlerDBDown(t *testing.T) {
	rec, out := post(t, &plcevent.MockService{Err: errors.New("connection refused")}, 1<<20, "application/json", "{}")
	if rec.Code != http.StatusServiceUnavailable || out["code"] != "MES-DB-001" || out["request_id"] == "" {
		t.Fatalf("status %d body %v", rec.Code, out)
	}
	if msg, _ := out["message"].(string); strings.Contains(msg, "connection refused") {
		t.Fatalf("internal error leaked: %q", msg)
	}
}
