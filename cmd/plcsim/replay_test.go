package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// replayInput has 12 lines: press_01 x5, press_02 x3, and 4 for the mes lane
// (null machine, missing machine, empty machine, malformed JSON), plus blanks.
const replayInput = `{"xid":"a1","machine_id":"press_01","seq":1}
{"xid":"m1","machine_id":null,"seq":1}
{"xid":"b1","machine_id":"press_02","seq":1}
{"xid":"a2","machine_id":"press_01","seq":2}

{"xid":"m2","seq":2}
{"xid":"a3","machine_id":"press_01","seq":3}
{"xid":"b2","machine_id":"press_02","seq":2}
{"xid":"m3","machine_id":"","seq":3}
not json at all
{"xid":"a4","machine_id":"press_01","seq":4}
{"xid":"b3","machine_id":"press_02","seq":3}
{"xid":"a5","machine_id":"press_01","seq":5}
`

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

func TestReadLanes(t *testing.T) {
	tests := []struct {
		name  string
		limit int
		want  map[string][]string // lane -> xids in order
	}{
		{
			name: "all lines",
			want: map[string][]string{
				"mes":      {"m1", "m2", "m3", "not json at all"},
				"press_01": {"a1", "a2", "a3", "a4", "a5"},
				"press_02": {"b1", "b2", "b3"},
			},
		},
		{
			name:  "limit counts non-blank lines in file order",
			limit: 5,
			want: map[string][]string{
				"mes":      {"m1", "m2"},
				"press_01": {"a1", "a2"},
				"press_02": {"b1"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lanes, err := readLanes(strings.NewReader(replayInput), tt.limit)
			if err != nil {
				t.Fatal(err)
			}
			if len(lanes) != len(tt.want) {
				t.Fatalf("got %d lanes, want %d", len(lanes), len(tt.want))
			}
			for i, l := range lanes {
				if i > 0 && lanes[i-1].name >= l.name {
					t.Errorf("lanes not sorted: %s before %s", lanes[i-1].name, l.name)
				}
				var got []string
				for _, line := range l.lines {
					var v struct{ XID string }
					if json.Unmarshal(line, &v) != nil {
						got = append(got, string(line))
						continue
					}
					got = append(got, v.XID)
				}
				if fmt.Sprint(got) != fmt.Sprint(tt.want[l.name]) {
					t.Errorf("lane %s = %v, want %v", l.name, got, tt.want[l.name])
				}
			}
		})
	}
}

func TestMakeBatches(t *testing.T) {
	lines := [][]byte{[]byte(`{"n":1}`), []byte(`{"n":2}`), []byte(`{"n":3}`), []byte(`{"n":4}`), []byte(`{"n":5}`)}
	tests := []struct {
		size      int
		wantSizes []int
	}{
		{size: 2, wantSizes: []int{2, 2, 1}},
		{size: 5, wantSizes: []int{5}},
		{size: 50, wantSizes: []int{5}},
		{size: 1, wantSizes: []int{1, 1, 1, 1, 1}},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint("size_", tt.size), func(t *testing.T) {
			got := makeBatches(lines, tt.size)
			if len(got) != len(tt.wantSizes) {
				t.Fatalf("got %d batches, want %d", len(got), len(tt.wantSizes))
			}
			var all bytes.Buffer
			for i, b := range got {
				if b.lines != tt.wantSizes[i] || bytes.Count(b.body, []byte("\n")) != b.lines {
					t.Errorf("batch %d: lines=%d newlines=%d, want %d", i, b.lines, bytes.Count(b.body, []byte("\n")), tt.wantSizes[i])
				}
				all.Write(b.body)
			}
			if want := `{"n":1}` + "\n" + `{"n":2}` + "\n" + `{"n":3}` + "\n" + `{"n":4}` + "\n" + `{"n":5}` + "\n"; all.String() != want {
				t.Errorf("concatenated batches = %q", all.String())
			}
		})
	}
}

// laneService is a fake ingest endpoint for replay: it checks the NDJSON
// content type, records per-machine seq order, tracks peak concurrency and
// fails every batch from failMachine with a 500.
type laneService struct {
	t           *testing.T
	failMachine string

	inFlight, peak atomic.Int32
	mu             sync.Mutex
	seqs           map[string][]int
}

func (s *laneService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := s.inFlight.Add(1)
	defer s.inFlight.Add(-1)
	for {
		p := s.peak.Load()
		if n <= p || s.peak.CompareAndSwap(p, n) {
			break
		}
	}
	time.Sleep(5 * time.Millisecond) // overlap concurrent lanes

	if ct := r.Header.Get("Content-Type"); ct != contentTypeNDJSON {
		s.t.Errorf("content type = %q, want %q", ct, contentTypeNDJSON)
	}
	lines := 0
	failed := false
	sc := bufio.NewScanner(r.Body)
	for sc.Scan() {
		lines++
		var v struct {
			MachineID *string `json:"machine_id"`
			Seq       int     `json:"seq"`
		}
		if json.Unmarshal(sc.Bytes(), &v) != nil {
			continue
		}
		m := laneName(sc.Bytes())
		if m == s.failMachine {
			failed = true
		}
		s.mu.Lock()
		s.seqs[m] = append(s.seqs[m], v.Seq)
		s.mu.Unlock()
	}
	if failed {
		http.Error(w, `{"code":"MES-DB-001"}`, http.StatusInternalServerError)
		return
	}
	// Every batch: all lines accepted, one duplicate, one soft fault, one reject.
	fmt.Fprintf(w, `{"request_id":"r","accepted":%d,"duplicates":1,"soft_faults":1,"rejected":[{"line":1,"xid":"x","code":"unknown_event_type"}]}`, lines)
}

func TestReplay(t *testing.T) {
	tests := []struct {
		name        string
		lanes       int
		shuffle     bool
		failMachine string
		want        replaySummary
	}{
		{
			name: "all lanes, batch 2",
			// mes 4 lines -> 2 batches, press_01 5 -> 3, press_02 3 -> 2
			want: replaySummary{Lines: 12, Batches: 7, Accepted: 12, Duplicates: 7, SoftFaults: 7, Rejected: 7},
		},
		{
			name:  "one lane at a time",
			lanes: 1,
			want:  replaySummary{Lines: 12, Batches: 7, Accepted: 12, Duplicates: 7, SoftFaults: 7, Rejected: 7},
		},
		{
			name:    "shuffle keeps totals",
			shuffle: true,
			want:    replaySummary{Lines: 12, Batches: 7, Accepted: 12, Duplicates: 7, SoftFaults: 7, Rejected: 7},
		},
		{
			name:        "failed batches counted as http errors",
			failMachine: "press_02",
			want:        replaySummary{Lines: 12, Batches: 7, Accepted: 9, Duplicates: 5, SoftFaults: 5, Rejected: 5, HTTPErrors: 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &laneService{t: t, failMachine: tt.failMachine, seqs: map[string][]int{}}
			srv := httptest.NewServer(svc)
			defer srv.Close()

			lanes, err := readLanes(strings.NewReader(replayInput), 0)
			if err != nil {
				t.Fatal(err)
			}
			c := newClient(globalFlags{url: srv.URL, timeout: time.Second}, io.Discard)
			got := replay(context.Background(), c, lanes, replayOptions{batch: 2, lanes: tt.lanes, shuffle: tt.shuffle}, discardLogger())

			got.Elapsed = 0
			if got != tt.want {
				t.Errorf("summary = %+v\n     want %+v", got, tt.want)
			}
			if tt.lanes > 0 && int(svc.peak.Load()) > tt.lanes {
				t.Errorf("peak concurrent requests = %d, want <= %d", svc.peak.Load(), tt.lanes)
			}
			if !tt.shuffle {
				for m, seqs := range svc.seqs {
					for i := 1; i < len(seqs); i++ {
						if seqs[i] <= seqs[i-1] {
							t.Errorf("lane %s out of file order: %v", m, seqs)
							break
						}
					}
				}
			}
		})
	}
}

func TestReplayCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(path, []byte(replayInput), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("sends and prints summary", func(t *testing.T) {
		svc := &laneService{t: t, seqs: map[string][]int{}}
		srv := httptest.NewServer(svc)
		defer srv.Close()
		var stderr bytes.Buffer
		if err := run(context.Background(), []string{"replay", "-url", srv.URL, "-file", path, "-batch", "2", "-limit", "5"}, io.Discard, &stderr); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"lines sent:  5", "batches:     3", "accepted:    5", "http errors: 0"} {
			if !strings.Contains(stderr.String(), want) {
				t.Errorf("summary missing %q:\n%s", want, stderr.String())
			}
		}
	})

	t.Run("failed batches exit non-zero", func(t *testing.T) {
		svc := &laneService{t: t, failMachine: "press_01", seqs: map[string][]int{}}
		srv := httptest.NewServer(svc)
		defer srv.Close()
		err := run(context.Background(), []string{"replay", "-url", srv.URL, "-file", path}, io.Discard, io.Discard)
		if !errors.Is(err, errReplayFailures) {
			t.Errorf("err = %v, want errReplayFailures", err)
		}
	})

	t.Run("dry run prints ndjson batches", func(t *testing.T) {
		var stdout bytes.Buffer
		if err := run(context.Background(), []string{"replay", "-dry-run", "-file", path, "-batch", "50"}, &stdout, io.Discard); err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(stdout.String(), "\n"); got != 12 {
			t.Errorf("dry run printed %d lines, want 12:\n%s", got, stdout.String())
		}
	})
}
