package store

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ptapayan9/dataset/internal/plc"
)

type cycleRow struct {
	status                 string
	deviation              int
	duration               *int
	componentParent, order string
	failure                *string
}

func getCycle(t *testing.T, s *Store, cycleID string) cycleRow {
	t.Helper()
	var c cycleRow
	err := s.pool.QueryRow(context.Background(), `
		SELECT c.status, c.deviation_seconds, c.duration_seconds, COALESCE(p.parent_part_id, ''), c.order_id, c.failure::text
		FROM cycle c JOIN part p ON p.id = c.component_part_id WHERE c.cycle_id = $1`, cycleID).
		Scan(&c.status, &c.deviation, &c.duration, &c.componentParent, &c.order, &c.failure)
	if err != nil {
		t.Fatalf("get cycle %s: %v", cycleID, err)
	}
	return c
}

func cycleStart(xid, cycleID, component string, ts time.Time) map[string]any {
	return map[string]any{
		"xid": xid, "timestamp": ts.Format(time.RFC3339), "event_type": "cycle_start", "quantity": 0,
		"metadata": map[string]any{"cycle_id": cycleID, "component_id": component},
	}
}

func cycleDone(xid, cycleID, component string, ts time.Time, cycleSeconds int, extra map[string]any) map[string]any {
	meta := map[string]any{"cycle_id": cycleID, "component_id": component, "cycle_time_seconds": cycleSeconds}
	for k, v := range extra {
		meta[k] = v
	}
	return map[string]any{
		"xid": xid, "timestamp": ts.Format(time.RFC3339), "event_type": "cycle_completed", "quantity": 7,
		"metadata": meta,
	}
}

func TestCycleStartThenComplete(t *testing.T) {
	s := newTestStore(t)
	mustIngest(t, s, cycleStart("evt_s", "cyc_1", "part_1-c01", baseTime))
	if c := getCycle(t, s, "cyc_1"); c.status != string(plc.CycleOpen) {
		t.Fatalf("after start: %+v", c)
	}
	r := mustIngest(t, s, cycleDone("evt_c", "cyc_1", "part_1-c01", baseTime.Add(12*time.Minute), 720, nil))
	if len(r.Faults) != 0 {
		t.Fatalf("faults = %v", r.Faults)
	}
	c := getCycle(t, s, "cyc_1")
	if c.status != string(plc.CyclePassed) || c.deviation != 0 || c.duration == nil || *c.duration != 720 {
		t.Fatalf("cycle = %+v", c)
	}
}

func TestCycleCompleteThenStart(t *testing.T) {
	s := newTestStore(t)
	d := 28*time.Minute + 14*time.Second
	failure := map[string]any{"reason_code": "cure_overrun", "breakdown_seconds": map[string]any{"cure": 1694}}
	mustIngest(t, s, cycleDone("evt_c", "cyc_2", "part_1-c02", baseTime.Add(d), 1694, map[string]any{"failure": failure}))
	if c := getCycle(t, s, "cyc_2"); c.status != string(plc.CycleMissingStart) {
		t.Fatalf("after completion: %+v", c)
	}
	mustIngest(t, s, cycleStart("evt_s", "cyc_2", "part_1-c02", baseTime))
	c := getCycle(t, s, "cyc_2")
	if c.status != string(plc.CycleFailed) || c.deviation != 794 || c.duration == nil || *c.duration != 1694 {
		t.Fatalf("cycle = %+v", c)
	}
	if c.failure == nil || *c.failure == "" {
		t.Fatal("failure breakdown not stored")
	}
}

func TestCycleTimeMismatch(t *testing.T) {
	s := newTestStore(t)
	mustIngest(t, s, cycleStart("evt_s", "cyc_3", "part_1-c01", baseTime))
	r := mustIngest(t, s, cycleDone("evt_c", "cyc_3", "part_1-c01", baseTime.Add(600*time.Second), 610, nil))
	if !hasFault(r.Faults, plc.CodeCycleTimeMismatch) {
		t.Fatalf("faults = %v", r.Faults)
	}
	if c := getCycle(t, s, "cyc_3"); c.duration == nil || *c.duration != 600 || c.status != string(plc.CyclePassed) {
		t.Fatalf("cycle = %+v", c)
	}
}

func TestComponentIsChildPart(t *testing.T) {
	s := newTestStore(t)
	mustIngest(t, s, cycleStart("evt_s", "cyc_4", "part_1-c03", baseTime))
	var orderPart string
	if err := s.pool.QueryRow(context.Background(), `SELECT part_id FROM manufacturing_order WHERE source_id = 'job_1'`).Scan(&orderPart); err != nil {
		t.Fatal(err)
	}
	if c := getCycle(t, s, "cyc_4"); c.componentParent != orderPart {
		t.Fatalf("component parent = %q, order part = %q", c.componentParent, orderPart)
	}
}

func TestComponentConcurrentFirstSight(t *testing.T) {
	s := newTestStore(t)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ov := cycleStart(fmt.Sprintf("evt_%02d", i), fmt.Sprintf("cyc_%02d", i), "part_1-c09", baseTime.Add(time.Duration(i)*time.Minute))
			ov["job_id"] = fmt.Sprintf("job_%02d", i%4)
			e, faults := mkEvent(t, ov)
			if _, err := s.IngestLine(context.Background(), "req", e, faults); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("ingest: %v", err)
	}
	if n := count(t, s, `SELECT count(*) FROM part WHERE source_id = 'part_1-c09'`); n != 1 {
		t.Fatalf("component rows = %d", n)
	}
	if n := count(t, s, `SELECT count(*) FROM cycle`); n != 20 {
		t.Fatalf("cycles = %d", n)
	}
}
