package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/internal/plc"
	"github.com/ptapayan9/dataset/internal/store"
)

// fakeStore records calls; dup marks xids to report as duplicates.
type fakeStore struct {
	mu         sync.Mutex
	ingested   []string
	rejected   []plc.Code
	dup        map[string]bool
	err        error
	lastFilter store.CycleFilter
}

func (f *fakeStore) IngestLine(_ context.Context, _ string, e plc.Event, faults []plc.Fault) (store.LineResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return store.LineResult{}, f.err
	}
	f.ingested = append(f.ingested, e.XID)
	if f.dup[e.XID] {
		return store.LineResult{Outcome: store.OutcomeDuplicate}, nil
	}
	return store.LineResult{Outcome: store.OutcomeAccepted, Faults: faults}, nil
}

func (f *fakeStore) RecordRejected(_ context.Context, _, _ string, code plc.Code, _ string, _ []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rejected = append(f.rejected, code)
	return f.err
}

func (f *fakeStore) Ping(context.Context) error { return f.err }

func (f *fakeStore) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.ingested) + len(f.rejected)
}

func registry() plc.Registry {
	reg := plc.Registry{}
	for _, t := range plc.DefaultTypes() {
		reg[t] = struct{}{}
	}
	return reg
}

func newTestHandler(f *fakeStore, maxBody int64) http.Handler {
	return New(f, registry(), slog.New(slog.NewTextHandler(io.Discard, nil)), maxBody)
}

func evLine(id string) string {
	return `{"xid":"` + id + `","timestamp":"2026-07-03T13:41:56Z","event_type":"tool_ready","job_id":"job_1","machine_id":"m1"}`
}

func post(t *testing.T, h http.Handler, contentType, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/plc/events", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response not JSON: %q", rec.Body.String())
	}
	return rec, out
}

func TestIngestNDJSONSummary(t *testing.T) {
	f := &fakeStore{dup: map[string]bool{}}
	h := newTestHandler(f, 1<<20)
	// The fake reports the second "A" as a duplicate.
	f.dup["A2"] = true
	body := strings.Join([]string{evLine("A"), evLine("B"), evLine("A2"), `{"xid":`, evLine("C")}, "\n")
	rec, out := post(t, h, "application/x-ndjson", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	var resp IngestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Accepted != 3 || resp.Duplicates != 1 || len(resp.Rejected) != 1 {
		t.Fatalf("resp = %+v", resp)
	}
	if resp.Rejected[0].Line != 4 || resp.Rejected[0].Code != plc.CodeMalformedJSON {
		t.Fatalf("rejected = %+v", resp.Rejected)
	}
	if out["request_id"] == "" || rec.Header().Get("X-Request-ID") != out["request_id"] {
		t.Fatalf("request id header %q vs body %v", rec.Header().Get("X-Request-ID"), out["request_id"])
	}
}

func TestIngestRejectedLineKeepsXID(t *testing.T) {
	f := &fakeStore{}
	body := `{"xid":"evt_bad","timestamp":"2026-07-03T13:41:56Z","event_type":"cycle_paused","job_id":"job_1"}`
	rec, _ := post(t, newTestHandler(f, 1<<20), "application/json", body)
	var resp IngestResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp) // shape already checked by post
	if len(resp.Rejected) != 1 || resp.Rejected[0].XID != "evt_bad" || resp.Rejected[0].Code != plc.CodeUnknownEventType {
		t.Fatalf("rejected = %+v", resp.Rejected)
	}
}

func TestIngestLineNumbers(t *testing.T) {
	f := &fakeStore{}
	body := "\n" + evLine("A") + "\r\n\n" + `{"xid":` + "\n"
	rec, _ := post(t, newTestHandler(f, 1<<20), "application/x-ndjson", body)
	var resp IngestResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp) // shape already checked by post
	if resp.Accepted != 1 || len(resp.Rejected) != 1 || resp.Rejected[0].Line != 4 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestIngestSoftFaultsCounted(t *testing.T) {
	f := &fakeStore{}
	body := `{"xid":"e1","timestamp":"2026-07-03T13:41:56Z","event_type":"tool_ready","job_id":"job_1","machine_id":null}`
	rec, _ := post(t, newTestHandler(f, 1<<20), "application/json", body)
	var resp IngestResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp) // shape already checked by post
	if resp.Accepted != 1 || resp.SoftFaults != 1 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestIngestBodyTooLarge(t *testing.T) {
	f := &fakeStore{}
	body := evLine("A") + "\n" + evLine("B") + "\n" + strings.Repeat(" ", 200)
	rec, out := post(t, newTestHandler(f, 100), "application/x-ndjson", body)
	if rec.Code != http.StatusRequestEntityTooLarge || out["code"] != string(plc.CodeBodyTooLarge) {
		t.Fatalf("status = %d body = %v", rec.Code, out)
	}
	if f.calls() != 0 {
		t.Fatalf("store saw %d calls, want 0", f.calls())
	}
}

func TestIngestUnsupportedContentType(t *testing.T) {
	rec, out := post(t, newTestHandler(&fakeStore{}, 1<<20), "text/plain", evLine("A"))
	if rec.Code != http.StatusUnsupportedMediaType || out["code"] != string(plc.CodeUnsupportedContentType) {
		t.Fatalf("status = %d body = %v", rec.Code, out)
	}
}

func TestIngestDBDown(t *testing.T) {
	f := &fakeStore{err: errors.New("connection refused")}
	rec, out := post(t, newTestHandler(f, 1<<20), "application/json", evLine("A"))
	if rec.Code != http.StatusServiceUnavailable || out["code"] != string(plc.CodeDBUnavailable) || out["request_id"] == "" {
		t.Fatalf("status = %d body = %v", rec.Code, out)
	}
}

func TestRequestIDEchoed(t *testing.T) {
	h := newTestHandler(&fakeStore{}, 1<<20)
	valid := xid.New().String()
	for _, tc := range []struct{ in string }{{valid}, {"not-an-xid"}, {""}} {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("X-Request-ID", tc.in)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		got := rec.Header().Get("X-Request-ID")
		if _, err := xid.FromString(got); err != nil {
			t.Fatalf("in %q: response id %q is not an xid", tc.in, got)
		}
		if tc.in == valid && got != valid {
			t.Fatalf("valid id not echoed: %q", got)
		}
	}
}

func TestReadyz(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{{nil, http.StatusOK}, {errors.New("down"), http.StatusServiceUnavailable}} {
		rec := httptest.NewRecorder()
		newTestHandler(&fakeStore{err: tc.err}, 1<<20).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if rec.Code != tc.want {
			t.Fatalf("readyz with err=%v: %d", tc.err, rec.Code)
		}
	}
}

func TestRequestLogHasRoute(t *testing.T) {
	var buf strings.Builder
	h := New(&fakeStore{}, registry(), slog.New(slog.NewJSONHandler(&buf, nil)), 1<<20)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if !strings.Contains(buf.String(), `"route":"GET /healthz"`) {
		t.Fatalf("log = %s", buf.String())
	}
}
