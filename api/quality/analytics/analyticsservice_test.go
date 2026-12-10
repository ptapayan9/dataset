package analytics_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/api/quality/analytics"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"
	"github.com/ptapayan9/dataset/model"
)

const failure = `{"reason_code":"tool_change_overrun","breakdown_seconds":{"tool_change":900,"cure":300},
 "phases":[
  {"phase":"tool_change","seconds":900,"details":{"old_tool":"tool_20","reason":"broken","tool_wait_seconds":500},
   "alarms":[{"code":"TC-204","message":"tool clamp retry"},{"code":"TC-204","message":"tool clamp retry"}]},
  {"phase":"cure","seconds":300,"details":{},"alarms":[{"code":"CU-118","message":"temperature below setpoint"}]}]}`

// seed: job_1 on press_01 has 2 passed (600 s, 720 s) and 1 failed (1200 s, tool change);
// job_2 on press_02 has 1 failed (1200 s) with the same failure.
func seed(t *testing.T, db *datastore.DB) {
	t.Helper()
	base := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	_, err := db.Pool.Exec(context.Background(), `
		INSERT INTO part (id, source_id, partnumber, created_by) VALUES ('p1', 'part_1', 'part_1', 't'), ('c1', 'part_1-c01', 'part_1-c01', 't');
		INSERT INTO customer (id, source_id, name, created_by) VALUES ('cu1', 'cust_1', 'cust_1', 't');
		INSERT INTO manufacturing_order (id, source_id, part_id, customer_id, state, created_by) VALUES
		  ('o1', 'job_1', 'p1', 'cu1', 'WIP', 't'), ('o2', 'job_2', 'p1', 'cu1', 'WIP', 't');`)
	if err != nil {
		t.Fatal(err)
	}
	add := func(id, order, machine string, startMin, secs int, status string, dev int, fail *string) {
		start := base.Add(time.Duration(startMin) * time.Minute)
		_, err := db.Pool.Exec(context.Background(), `
			INSERT INTO cycle (id, cycle_id, order_id, component_part_id, machine_id, started_at, completed_at,
			                   duration_seconds, status, deviation_seconds, failure, created_by)
			VALUES ($1, $1, $2, 'c1', $3, $4, $5, $6, $7, $8, $9, 't')`,
			id, order, machine, start, start.Add(time.Duration(secs)*time.Second), secs, status, dev, fail)
		if err != nil {
			t.Fatal(err)
		}
	}
	f := failure
	add("cyc_1", "o1", "press_01", 0, 600, "passed", 0, nil)
	add("cyc_2", "o1", "press_01", 20, 720, "passed", 0, nil)
	add("cyc_3", "o1", "press_01", 40, 1200, "failed", 300, &f)
	add("cyc_4", "o2", "press_02", 0, 1200, "failed", 300, &f)
}

func inTx[T any](t *testing.T, db *datastore.DB, fn func(rc *reqctx.Context) (T, error)) (T, error) {
	t.Helper()
	var out T
	err := db.InTx(context.Background(), pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		out, err = fn(reqctx.New(context.Background(), "r", nil, nil).WithTx(tx))
		return err
	})
	return out, err
}

func TestShopFloor(t *testing.T) {
	db := testdb.New(t, "analytics")
	seed(t, db)
	s := analytics.NewService(nil)
	sf, err := inTx(t, db, s.ShopFloor)
	if err != nil {
		t.Fatal(err)
	}
	if sf.Cycles != 4 || math.Abs(sf.PassRate-0.5) > 1e-9 || sf.CycleTimeS.P50 != 960 {
		t.Fatalf("summary = %+v", sf)
	}
	if len(sf.TopReasons) != 1 || sf.TopReasons[0].ReasonCode != "tool_change_overrun" || sf.TopReasons[0].Count != 2 || sf.TopReasons[0].AvgOverrunSeconds != 300 {
		t.Fatalf("reasons = %+v", sf.TopReasons)
	}
	if len(sf.WorstPress) != 2 || sf.WorstPress[0].Failed != 1 {
		t.Fatalf("presses = %+v", sf.WorstPress)
	}
	if len(sf.ToolChanges) != 1 || sf.ToolChanges[0].ToolID != "tool_20" || sf.ToolChanges[0].Changes != 2 ||
		sf.ToolChanges[0].TotalSeconds != 1800 || sf.ToolChanges[0].AvgWaitSeconds != 500 || sf.ToolChanges[0].BrokenOrWornRate != 1 {
		t.Fatalf("tools = %+v", sf.ToolChanges)
	}
	if len(sf.TopAlarms) != 2 || sf.TopAlarms[0].Code != "TC-204" || sf.TopAlarms[0].Count != 4 {
		t.Fatalf("alarms = %+v", sf.TopAlarms)
	}
	if len(sf.PhaseTotals) != 2 || sf.PhaseTotals[0].Phase != "tool_change" || sf.PhaseTotals[0].TotalSeconds != 1800 {
		t.Fatalf("phases = %+v", sf.PhaseTotals)
	}
}

func TestJob(t *testing.T) {
	db := testdb.New(t, "analytics")
	seed(t, db)
	s := analytics.NewService(nil)
	j, err := inTx(t, db, func(rc *reqctx.Context) (model.JobAnalytics, error) { return s.Job(rc, "job_1") })
	if err != nil {
		t.Fatal(err)
	}
	if j.Cycles != 3 || j.Passed != 2 || j.Failed != 1 || *j.PartID != "part_1" || *j.CustomerID != "cust_1" || *j.State != "WIP" {
		t.Fatalf("job = %+v", j)
	}
	if len(j.Timeline) != 3 || j.Timeline[0].CycleID != "cyc_1" || j.Timeline[2].Status != "failed" {
		t.Fatalf("timeline = %+v", j.Timeline)
	}
	if len(j.Machines) != 1 || j.Machines[0] != "press_01" || len(j.Components) != 1 || j.Components[0].Passed != 2 {
		t.Fatalf("machines %v components %+v", j.Machines, j.Components)
	}
	if len(j.TopAlarms) != 2 || j.TopAlarms[0].Count != 2 || len(j.ToolChanges) != 1 || j.ToolChanges[0].Changes != 1 {
		t.Fatalf("alarms %+v tools %+v", j.TopAlarms, j.ToolChanges)
	}

	_, err = inTx(t, db, func(rc *reqctx.Context) (model.JobAnalytics, error) { return s.Job(rc, "job_404") })
	if !errors.Is(err, errorhandler.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, msg := errorhandler.Classify(err); msg != "order not found" {
		t.Fatalf("message = %q", msg)
	}
}

type fakeSnap struct{}

func (fakeSnap) Snapshot(time.Time) model.ServiceMetrics {
	return model.ServiceMetrics{RequestsTotal: 7}
}

func TestServiceMetrics(t *testing.T) {
	got := analytics.NewService(fakeSnap{}).ServiceMetrics(reqctx.New(context.Background(), "r", nil, nil))
	if got.RequestsTotal != 7 {
		t.Fatalf("metrics = %+v", got)
	}
}
