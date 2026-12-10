package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// seedCycles: press_01 has 2 passed + 1 failed, press_02 has 1 open.
func seedCycles(t *testing.T, s *Store) {
	t.Helper()
	add := func(id string, machine string, minutes int, complete bool, job string) {
		start := cycleStart("s_"+id, id, "part_1-c01", baseTime)
		start["machine_id"], start["job_id"] = machine, job
		mustIngest(t, s, start)
		if complete {
			done := cycleDone("c_"+id, id, "part_1-c01", baseTime.Add(time.Duration(minutes)*time.Minute), minutes*60,
				map[string]any{"failure": map[string]any{"reason_code": "cure_overrun"}})
			done["machine_id"], done["job_id"] = machine, job
			mustIngest(t, s, done)
		}
	}
	add("cyc_a", "press_01", 10, true, "job_1")
	add("cyc_b", "press_01", 12, true, "job_1")
	add("cyc_c", "press_01", 20, true, "job_2")
	add("cyc_d", "press_02", 0, false, "job_2")
}

func TestGetOrder(t *testing.T) {
	s := newTestStore(t)
	seedCycles(t, s)
	ctx := context.Background()
	if _, err := s.GetOrder(ctx, "job_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	o, err := s.GetOrder(ctx, "job_2")
	if err != nil {
		t.Fatal(err)
	}
	if o.JobID != "job_2" || len(o.Events) != 3 || len(o.Components) != 1 {
		t.Fatalf("order = %+v", o)
	}
	c := o.Components[0]
	if c.ComponentID != "part_1-c01" || c.Failed != 1 || c.Open != 1 || c.Passed != 0 {
		t.Fatalf("component = %+v", c)
	}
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
