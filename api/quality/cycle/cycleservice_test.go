package cycle_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"
	"github.com/ptapayan9/dataset/model"
)

var (
	window   = model.Window{Min: 5 * time.Minute, Max: 15 * time.Minute}
	baseTime = time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
)

func TestEvaluate(t *testing.T) {
	at := func(sec int) *time.Time { v := baseTime.Add(time.Duration(sec) * time.Second); return &v }
	tests := []struct {
		name       string
		start, end *time.Time
		want       model.CycleStatus
		wantDev    int
	}{
		{"start_only", at(0), nil, model.CycleOpen, 0},
		{"end_only", nil, at(0), model.CycleMissingStart, 0},
		{"min_edge", at(0), at(300), model.CyclePassed, 0},
		{"max_edge", at(0), at(900), model.CyclePassed, 0},
		{"too_short", at(0), at(299), model.CycleFailed, 1},
		{"too_long", at(0), at(1694), model.CycleFailed, 794},
	}
	for _, tt := range tests {
		if got, dev := cycle.Evaluate(tt.start, tt.end, window); got != tt.want || dev != tt.wantDev {
			t.Errorf("%s: got %s,%d want %s,%d", tt.name, got, dev, tt.want, tt.wantDev)
		}
	}
}

type fixture struct {
	t   *testing.T
	db  *datastore.DB
	svc cycle.Service
}

func newFixture(t *testing.T) *fixture {
	return &fixture{t: t, db: testdb.New(t, "cycle"), svc: cycle.NewService(part.NewService(), window)}
}

func (f *fixture) inTx(fn func(rc *reqctx.Context) error) {
	f.t.Helper()
	err := f.db.InTx(context.Background(), pgx.TxOptions{}, func(tx pgx.Tx) error {
		return fn(reqctx.New(context.Background(), "req", nil, nil).WithTx(tx))
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// order inserts an order for jobID whose part is part_1 and returns (orderID, partID).
func (f *fixture) order(jobID string) (string, string) {
	f.t.Helper()
	var orderID, partID string
	f.inTx(func(rc *reqctx.Context) error {
		p, err := part.NewService().FindOrCreate(rc, "part_1", "carbon", nil, "test")
		if err != nil {
			return err
		}
		partID = *p
		orderID = "ord_" + jobID
		_, err = rc.Tx().Exec(rc, `INSERT INTO manufacturing_order (id, source_id, part_id, created_by) VALUES ($1, $2, $3, 'test') ON CONFLICT DO NOTHING`, orderID, jobID, partID)
		return err
	})
	return orderID, partID
}

func start(cycleID, component, machine string, ts time.Time) model.Event {
	return model.Event{Type: model.TypeCycleStart, Timestamp: ts, CycleID: cycleID, ComponentID: component, MachineID: machine, Material: "carbon"}
}

func done(cycleID, component, machine string, ts time.Time, seconds float64, meta map[string]any) model.Event {
	return model.Event{Type: model.TypeCycleCompleted, Timestamp: ts, CycleID: cycleID, ComponentID: component, MachineID: machine,
		Quantity: 7, CycleTimeSeconds: &seconds, Metadata: meta, Material: "carbon"}
}

func (f *fixture) record(orderID, partID string, e model.Event) []model.Fault {
	f.t.Helper()
	var faults []model.Fault
	f.inTx(func(rc *reqctx.Context) error {
		// components are master data: the test loads the one it uses
		if _, err := part.NewService().FindOrCreate(rc, e.ComponentID, "carbon", &partID, "test"); err != nil {
			return err
		}
		var err error
		faults, err = f.svc.Record(rc, orderID, &partID, e, "test")
		return err
	})
	return faults
}

func (f *fixture) get(cycleID string) model.Cycle {
	f.t.Helper()
	var page model.CyclePage
	f.inTx(func(rc *reqctx.Context) error {
		var err error
		page, err = f.svc.List(rc, model.CycleFilter{Limit: 500})
		return err
	})
	for _, c := range page.Cycles {
		if c.CycleID == cycleID {
			return c
		}
	}
	f.t.Fatalf("cycle %s not found", cycleID)
	return model.Cycle{}
}

func TestStartThenComplete(t *testing.T) {
	f := newFixture(t)
	o, p := f.order("job_1")
	f.record(o, p, start("cyc_1", "part_1-c01", "press_01", baseTime))
	if c := f.get("cyc_1"); c.Status != string(model.CycleOpen) {
		t.Fatalf("after start: %+v", c)
	}
	if faults := f.record(o, p, done("cyc_1", "part_1-c01", "press_01", baseTime.Add(12*time.Minute), 720, nil)); len(faults) != 0 {
		t.Fatalf("faults = %v", faults)
	}
	c := f.get("cyc_1")
	if c.Status != string(model.CyclePassed) || *c.DeviationSeconds != 0 || *c.DurationSeconds != 720 {
		t.Fatalf("cycle = %+v", c)
	}
}

func TestCompleteThenStart(t *testing.T) {
	f := newFixture(t)
	o, p := f.order("job_1")
	failure := map[string]any{"failure": map[string]any{"reason_code": "cure_overrun"}}
	f.record(o, p, done("cyc_2", "part_1-c02", "press_01", baseTime.Add(1694*time.Second), 1694, failure))
	if c := f.get("cyc_2"); c.Status != string(model.CycleMissingStart) {
		t.Fatalf("after completion: %+v", c)
	}
	f.record(o, p, start("cyc_2", "part_1-c02", "press_01", baseTime))
	c := f.get("cyc_2")
	if c.Status != string(model.CycleFailed) || *c.DeviationSeconds != 794 || *c.DurationSeconds != 1694 || len(c.Failure) == 0 {
		t.Fatalf("cycle = %+v", c)
	}
}

func TestCycleTimeMismatch(t *testing.T) {
	f := newFixture(t)
	o, p := f.order("job_1")
	f.record(o, p, start("cyc_3", "part_1-c01", "press_01", baseTime))
	faults := f.record(o, p, done("cyc_3", "part_1-c01", "press_01", baseTime.Add(600*time.Second), 610, nil))
	if len(faults) != 1 || faults[0].Code != errorhandler.CodeCycleTimeMismatch {
		t.Fatalf("faults = %v", faults)
	}
	if c := f.get("cyc_3"); *c.DurationSeconds != 600 || c.Status != string(model.CyclePassed) {
		t.Fatalf("cycle = %+v", c)
	}
}

func TestComponentIsChildPart(t *testing.T) {
	f := newFixture(t)
	o, p := f.order("job_1")
	f.record(o, p, start("cyc_4", "part_1-c03", "press_01", baseTime))
	var parent string
	if err := f.db.Pool.QueryRow(context.Background(), `SELECT parent_part_id FROM part WHERE source_id = 'part_1-c03'`).Scan(&parent); err != nil {
		t.Fatal(err)
	}
	if parent != p {
		t.Fatalf("parent = %q, want %q", parent, p)
	}
}

func TestComponentConcurrentFirstSight(t *testing.T) {
	f := newFixture(t)
	o, p := f.order("job_1")
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := f.db.InTx(context.Background(), pgx.TxOptions{}, func(tx pgx.Tx) error {
				if _, err := part.NewService().FindOrCreate(reqctx.New(context.Background(), "r", nil, nil).WithTx(tx), "part_1-c09", "carbon", &p, "test"); err != nil {
					return err
				}
				_, err := f.svc.Record(reqctx.New(context.Background(), "r", nil, nil).WithTx(tx), o, &p,
					start(fmt.Sprintf("cyc_%02d", i), "part_1-c09", "press_01", baseTime), "test")
				return err
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var parts, cycles int
	_ = f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM part WHERE source_id = 'part_1-c09'`).Scan(&parts) // checked below
	_ = f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM cycle`).Scan(&cycles)                              // checked below
	if parts != 1 || cycles != 20 {
		t.Fatalf("component rows = %d, cycles = %d", parts, cycles)
	}
}

// seed: press_01 has 2 passed + 1 failed, press_02 has 1 open.
func seed(f *fixture) {
	o1, p := f.order("job_1")
	o2, _ := f.order("job_2")
	add := func(id, machine string, minutes int, complete bool, order string) {
		f.record(order, p, start(id, "part_1-c01", machine, baseTime))
		if complete {
			f.record(order, p, done(id, "part_1-c01", machine, baseTime.Add(time.Duration(minutes)*time.Minute), float64(minutes*60),
				map[string]any{"failure": map[string]any{"reason_code": "cure_overrun"}}))
		}
	}
	add("cyc_a", "press_01", 10, true, o1)
	add("cyc_b", "press_01", 12, true, o1)
	add("cyc_c", "press_01", 20, true, o2)
	add("cyc_d", "press_02", 0, false, o2)
}

func TestSummary(t *testing.T) {
	f := newFixture(t)
	seed(f)
	var sum model.Summary
	f.inTx(func(rc *reqctx.Context) error { var err error; sum, err = f.svc.Summary(rc); return err })
	if sum.Total != 4 || sum.Passed != 2 || sum.Failed != 1 || sum.Open != 1 || math.Abs(sum.PassRate-2.0/3.0) > 1e-9 {
		t.Fatalf("summary = %+v", sum)
	}
	if len(sum.Machines) != 2 || sum.Machines[0].MachineID != "press_01" || sum.Machines[0].AvgSeconds != 840 || sum.Machines[1].Open != 1 {
		t.Fatalf("machines = %+v", sum.Machines)
	}
}

func TestList(t *testing.T) {
	f := newFixture(t)
	seed(f)
	list := func(flt model.CycleFilter) model.CyclePage {
		var page model.CyclePage
		f.inTx(func(rc *reqctx.Context) error { var err error; page, err = f.svc.List(rc, flt); return err })
		return page
	}
	failed := list(model.CycleFilter{Status: "failed"})
	if len(failed.Cycles) != 1 || failed.Cycles[0].CycleID != "cyc_c" || failed.Cycles[0].JobID != "job_2" ||
		failed.Cycles[0].ComponentID != "part_1-c01" || *failed.Cycles[0].DeviationSeconds != 300 {
		t.Fatalf("failed = %+v", failed)
	}
	first := list(model.CycleFilter{MachineID: "press_01", Limit: 1})
	rest := list(model.CycleFilter{MachineID: "press_01", Limit: 10, Cursor: first.NextCursor})
	if len(first.Cycles) != 1 || first.NextCursor == "" || len(rest.Cycles) != 2 || rest.NextCursor != "" {
		t.Fatalf("paging: first %+v rest %+v", first, rest)
	}
	if byJob := list(model.CycleFilter{JobID: "job_1", ComponentID: "part_1-c01"}); len(byJob.Cycles) != 2 {
		t.Fatalf("by job = %+v", byJob)
	}
}

func TestSummaryJSONKeys(t *testing.T) {
	b, err := json.Marshal(model.Summary{Machines: []model.MachineSummary{{}}})
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatal(err)
	}
	var machines []map[string]any
	if err := json.Unmarshal(top["machines"], &machines); err != nil {
		t.Fatal(err)
	}
	if got := keys(top); fmt.Sprint(got) != "[failed machines missing_start open pass_rate passed total]" {
		t.Fatalf("summary keys = %v", got)
	}
	if got := keys(machines[0]); fmt.Sprint(got) != "[avg_seconds failed machine_id missing_start open p95_seconds passed]" {
		t.Fatalf("machine keys = %v", got)
	}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestRecordUnknownComponent(t *testing.T) {
	f := newFixture(t)
	o, p := f.order("job_1")
	err := f.db.InTx(context.Background(), pgx.TxOptions{}, func(tx pgx.Tx) error {
		_, err := f.svc.Record(reqctx.New(context.Background(), "r", nil, nil).WithTx(tx), o, &p, start("cyc_x", "part_1-c77", "press_01", baseTime), "test")
		return err
	})
	var e *errorhandler.Error
	if !errors.As(err, &e) || e.Code != errorhandler.CodeUnknownComponent {
		t.Fatalf("err = %v, want unknown component", err)
	}
}
