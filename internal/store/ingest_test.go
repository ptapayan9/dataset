package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ptapayan9/dataset/internal/plc"
)

var baseTime = time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)

// mkEvent builds a PLC line from defaults plus overrides and parses it the same
// way the HTTP layer does. A nil override value deletes the key.
func mkEvent(t *testing.T, overrides map[string]any) (plc.Event, []plc.Fault) {
	t.Helper()
	m := map[string]any{
		"xid":         "evt_1",
		"timestamp":   baseTime.Format(time.RFC3339),
		"event_type":  "job_created",
		"job_id":      "job_1",
		"part_id":     "part_1",
		"customer_id": "cust_1",
		"customer":    map[string]any{"priority": "normal", "facility": "la_01"},
		"machine_id":  "press_01",
		"material":    "carbon_fiber_epoxy",
		"quantity":    10,
		"metadata":    map[string]any{},
	}
	for k, v := range overrides {
		if v == nil {
			delete(m, k)
			continue
		}
		m[k] = v
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	reg := plc.Registry{}
	for _, typ := range plc.DefaultTypes() {
		reg[typ] = struct{}{}
	}
	e, faults, err := plc.Parse(raw, reg)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return e, faults
}

func ingest(t *testing.T, s *Store, overrides map[string]any) (LineResult, error) {
	t.Helper()
	e, faults := mkEvent(t, overrides)
	return s.IngestLine(context.Background(), "req_test", e, faults)
}

func mustIngest(t *testing.T, s *Store, overrides map[string]any) LineResult {
	t.Helper()
	r, err := ingest(t, s, overrides)
	if err != nil {
		t.Fatalf("ingest %v: %v", overrides["xid"], err)
	}
	return r
}

func at(min int) string { return baseTime.Add(time.Duration(min) * time.Minute).Format(time.RFC3339) }

type orderRow struct {
	state, lastEvent string
	lastEventAt      *time.Time
	targetQty        *float64
	targetDue        *time.Time
}

func getOrder(t *testing.T, s *Store, job string) orderRow {
	t.Helper()
	var o orderRow
	var state, last *string
	err := s.pool.QueryRow(context.Background(), `
		SELECT o.state, e.name, o.last_event_at, o.target_quantity::float8, o.target_due
		FROM manufacturing_order o LEFT JOIN event e ON e.id = o.last_event
		WHERE o.source_id = $1`, job).Scan(&state, &last, &o.lastEventAt, &o.targetQty, &o.targetDue)
	if err != nil {
		t.Fatalf("get order %s: %v", job, err)
	}
	if state != nil {
		o.state = *state
	}
	if last != nil {
		o.lastEvent = *last
	}
	return o
}

func count(t *testing.T, s *Store, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func jobCreated(xid, ts string) map[string]any {
	return map[string]any{
		"xid": xid, "timestamp": ts, "event_type": "job_created", "machine_id": nil,
		"target_due_at": "2026-07-12T19:31:27Z", "target_quantity": 182,
		"metadata": map[string]any{"unit_price_estimate": 147.53, "tool_id": "tool_25"},
	}
}

func TestIngestDuplicate(t *testing.T) {
	s := newTestStore(t)
	ev := map[string]any{"xid": "evt_1", "timestamp": at(0), "event_type": "tool_ready"}
	mustIngest(t, s, ev)
	r := mustIngest(t, s, ev)
	if r.Outcome != OutcomeDuplicate {
		t.Fatalf("outcome = %s", r.Outcome)
	}
	if n := count(t, s, `SELECT count(*) FROM manufacturing_order_event`); n != 1 {
		t.Fatalf("history rows = %d", n)
	}

	_, err := ingest(t, s, map[string]any{"xid": "evt_1", "timestamp": at(0), "event_type": "tool_ready", "quantity": 11})
	var pe *plc.Error
	if !errors.As(err, &pe) || pe.Code != plc.CodeDuplicateConflict {
		t.Fatalf("err = %v, want duplicate conflict", err)
	}
	if n := count(t, s, `SELECT count(*) FROM ingest_fault WHERE code = $1 AND source_id = 'evt_1'`, string(plc.CodeDuplicateConflict)); n != 1 {
		t.Fatalf("conflict fault rows = %d", n)
	}
}

func TestIngestRecordsSoftFaults(t *testing.T) {
	s := newTestStore(t)
	r := mustIngest(t, s, map[string]any{"xid": "evt_1", "timestamp": at(0), "event_type": "tool_ready", "machine_id": nil})
	if !hasFault(r.Faults, plc.CodeMachineIDMissing) {
		t.Fatalf("faults = %v", r.Faults)
	}
	if n := count(t, s, `SELECT count(*) FROM ingest_fault WHERE code = $1`, string(plc.CodeMachineIDMissing)); n != 1 {
		t.Fatalf("fault rows = %d", n)
	}
	var machine string
	if err := s.pool.QueryRow(context.Background(), `SELECT machine_id FROM manufacturing_order_event`).Scan(&machine); err != nil {
		t.Fatal(err)
	}
	if machine != plc.UnknownMachine {
		t.Fatalf("machine = %q", machine)
	}
}

func TestIngestConcurrentSameJob(t *testing.T) {
	s := newTestStore(t)
	types := []string{"tool_ready", "job_started", "job_blocked", "job_unblocked", "inspection_passed", "shift_handoff"}
	const n = 50
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ov := map[string]any{
				"xid": fmt.Sprintf("evt_c%03d", i), "timestamp": at(i), "event_type": types[i%len(types)],
				"job_id": "job_9999", "customer_id": "cust_x", "part_id": "part_x",
			}
			if i == 25 {
				ov = jobCreated("evt_c025", at(i))
				ov["job_id"], ov["customer_id"], ov["part_id"] = "job_9999", "cust_x", "part_x"
			}
			e, faults := mkEvent(t, ov)
			if _, err := s.IngestLine(context.Background(), "req_c", e, faults); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("ingest: %v", err)
	}
	if got := count(t, s, `SELECT count(*) FROM manufacturing_order WHERE source_id = 'job_9999'`); got != 1 {
		t.Fatalf("orders = %d", got)
	}
	if got := count(t, s, `SELECT count(*) FROM customer WHERE source_id = 'cust_x'`); got != 1 {
		t.Fatalf("customers = %d", got)
	}
	if got := count(t, s, `SELECT count(*) FROM part WHERE source_id = 'part_x'`); got != 1 {
		t.Fatalf("parts = %d", got)
	}
	if got := count(t, s, `SELECT count(*) FROM manufacturing_order_event`); got != n {
		t.Fatalf("history = %d", got)
	}
	o := getOrder(t, s, "job_9999")
	if o.lastEventAt == nil || !o.lastEventAt.Equal(baseTime.Add((n-1)*time.Minute)) || o.targetQty == nil {
		t.Fatalf("order = %+v", o)
	}
}

func hasFault(faults []plc.Fault, c plc.Code) bool {
	for _, f := range faults {
		if f.Code == c {
			return true
		}
	}
	return false
}
