package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const okResponse = `{"request_id":"r1","accepted":1,"duplicates":0,"soft_faults":0,"rejected":[]}`

// fakeIngest records every request and answers with status and body.
type fakeIngest struct {
	t      *testing.T
	status int
	body   string

	mu       sync.Mutex
	requests []recorded
}

type recorded struct {
	contentType string
	body        []byte
}

func newFakeIngest(t *testing.T, status int, body string) (*fakeIngest, *httptest.Server) {
	f := &fakeIngest{t: t, status: status, body: body}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeIngest) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != eventsPath {
		f.t.Errorf("got %s %s, want POST %s", r.Method, r.URL.Path, eventsPath)
	}
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, recorded{contentType: r.Header.Get("Content-Type"), body: body})
	f.mu.Unlock()
	w.WriteHeader(f.status)
	io.WriteString(w, f.body)
}

func TestSendPostsJSON(t *testing.T) {
	f, srv := newFakeIngest(t, http.StatusOK, okResponse)
	var out bytes.Buffer
	err := run(context.Background(), []string{"send", "-url", srv.URL, "-type", "job_started", "-job", "job_0080", "-machine", "press_04"}, &out, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 1 {
		t.Fatalf("got %d requests, want 1", len(f.requests))
	}
	req := f.requests[0]
	if req.contentType != contentTypeJSON {
		t.Errorf("content type = %q, want %q", req.contentType, contentTypeJSON)
	}
	var ev Event
	if err := json.Unmarshal(req.body, &ev); err != nil {
		t.Fatalf("body is not one JSON object: %v", err)
	}
	if ev.EventType != "job_started" || ev.JobID != "job_0080" || *ev.MachineID != "press_04" {
		t.Errorf("unexpected event %+v", ev)
	}
	if strings.TrimSpace(out.String()) != okResponse {
		t.Errorf("stdout = %q, want service response", out.String())
	}
}

func TestSendNon2xxReturnsStatusError(t *testing.T) {
	_, srv := newFakeIngest(t, http.StatusUnprocessableEntity, `{"code":"MES-PLC-001"}`)
	err := run(context.Background(), []string{"send", "-url", srv.URL, "-type", "job_started", "-job", "j"}, io.Discard, io.Discard)
	var se *statusError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v, want *statusError", err)
	}
	if se.Status != http.StatusUnprocessableEntity || se.Body != `{"code":"MES-PLC-001"}` {
		t.Errorf("statusError = %+v", se)
	}
	if code := exitCode(err, discardLogger()); code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
}

func TestCyclePostsPairInOrder(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "normal", want: []string{eventCycleStart, eventCycleCompleted}},
		{name: "reverse", args: []string{"-reverse"}, want: []string{eventCycleCompleted, eventCycleStart}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, srv := newFakeIngest(t, http.StatusOK, okResponse)
			args := append([]string{"cycle", "-url", srv.URL, "-job", "job_1", "-machine", "press_01", "-component", "part_1020-c03", "-duration", "12m"}, tt.args...)
			var out bytes.Buffer
			if err := run(context.Background(), args, &out, io.Discard); err != nil {
				t.Fatal(err)
			}
			if len(f.requests) != 2 {
				t.Fatalf("got %d requests, want 2", len(f.requests))
			}
			cycleIDs := map[any]bool{}
			for i, req := range f.requests {
				if req.contentType != contentTypeJSON {
					t.Errorf("request %d content type = %q", i, req.contentType)
				}
				var ev Event
				if err := json.Unmarshal(req.body, &ev); err != nil {
					t.Fatal(err)
				}
				if ev.EventType != tt.want[i] {
					t.Errorf("request %d = %s, want %s", i, ev.EventType, tt.want[i])
				}
				cycleIDs[ev.Metadata[metaCycleID]] = true
			}
			if len(cycleIDs) != 1 {
				t.Errorf("cycle ids %v, want one shared id", cycleIDs)
			}
			if got := strings.Count(out.String(), okResponse); got != 2 {
				t.Errorf("printed %d responses, want 2", got)
			}
		})
	}
}

func TestDryRunDoesNotSend(t *testing.T) {
	f, srv := newFakeIngest(t, http.StatusOK, okResponse)
	var out bytes.Buffer
	err := run(context.Background(), []string{"cycle", "-dry-run", "-url", srv.URL, "-job", "j", "-component", "c"}, &out, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 0 {
		t.Errorf("dry run sent %d requests", len(f.requests))
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"event_type":"cycle_start"`) || !strings.Contains(lines[1], `"event_type":"cycle_completed"`) {
		t.Errorf("dry-run output:\n%s", out.String())
	}
}

func TestUsageErrorsExitTwo(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "no command", args: nil},
		{name: "unknown command", args: []string{"blast"}},
		{name: "unregistered type", args: []string{"send", "-dry-run", "-type", "bogus", "-job", "j"}},
		{name: "replay without file", args: []string{"replay"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := run(context.Background(), tt.args, io.Discard, io.Discard)
			if code := exitCode(err, discardLogger()); code != exitUsage {
				t.Errorf("exit code = %d (err %v), want %d", code, err, exitUsage)
			}
		})
	}
}
