package store

import (
	"context"
	"errors"
	"math"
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

func TestCycleSummary(t *testing.T) {
	s := newTestStore(t)
	seedCycles(t, s)
	sum, err := s.CycleSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 4 || sum.Passed != 2 || sum.Failed != 1 || sum.Open != 1 || sum.MissingStart != 0 {
		t.Fatalf("summary = %+v", sum)
	}
	if math.Abs(sum.PassRate-2.0/3.0) > 1e-9 {
		t.Fatalf("pass rate = %v", sum.PassRate)
	}
	if len(sum.Machines) != 2 || sum.Machines[0].MachineID != "press_01" || sum.Machines[0].Passed != 2 || sum.Machines[0].Failed != 1 {
		t.Fatalf("machines = %+v", sum.Machines)
	}
	if sum.Machines[0].AvgSeconds != 840 { // (600+720+1200)/3
		t.Fatalf("avg = %v", sum.Machines[0].AvgSeconds)
	}
	if sum.Machines[1].Open != 1 {
		t.Fatalf("press_02 = %+v", sum.Machines[1])
	}
}

func TestListCycles(t *testing.T) {
	s := newTestStore(t)
	seedCycles(t, s)
	ctx := context.Background()

	page, err := s.ListCycles(ctx, CycleFilter{Status: "failed"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Cycles) != 1 || page.Cycles[0].CycleID != "cyc_c" || page.Cycles[0].JobID != "job_2" ||
		page.Cycles[0].ComponentID != "part_1-c01" || len(page.Cycles[0].Failure) == 0 ||
		page.Cycles[0].DeviationSeconds == nil || *page.Cycles[0].DeviationSeconds != 300 {
		t.Fatalf("failed page = %+v", page)
	}

	first, err := s.ListCycles(ctx, CycleFilter{MachineID: "press_01", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Cycles) != 1 || first.NextCursor == "" {
		t.Fatalf("first page = %+v", first)
	}
	rest, err := s.ListCycles(ctx, CycleFilter{MachineID: "press_01", Limit: 10, Cursor: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(rest.Cycles) != 2 || rest.NextCursor != "" || rest.Cycles[0].CycleID == first.Cycles[0].CycleID {
		t.Fatalf("rest = %+v", rest)
	}

	byJob, err := s.ListCycles(ctx, CycleFilter{JobID: "job_1", ComponentID: "part_1-c01"})
	if err != nil || len(byJob.Cycles) != 2 {
		t.Fatalf("by job = %+v err=%v", byJob, err)
	}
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

func TestFaultSummary(t *testing.T) {
	s := newTestStore(t)
	mustIngest(t, s, map[string]any{"xid": "e1", "timestamp": at(0), "event_type": "tool_ready", "machine_id": nil})
	mustIngest(t, s, map[string]any{"xid": "e2", "timestamp": at(1), "event_type": "tool_ready", "machine_id": nil})
	got, err := s.FaultSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Code != "MES-PLC-101" || got[0].Count != 2 {
		t.Fatalf("faults = %+v", got)
	}
}
