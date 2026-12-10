package order_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/api/design/customer"
	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"
	"github.com/ptapayan9/dataset/model"
)

var baseTime = time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)

func at(min int) time.Time { return baseTime.Add(time.Duration(min) * time.Minute) }

func TestNextState(t *testing.T) {
	tests := []struct {
		typ    model.EventType
		meta   map[string]any
		want   model.OrderState
		wantOK bool
	}{
		{model.TypeJobCreated, nil, model.StateWIP, true},
		{model.TypeToolReady, nil, model.StateWIP, true},
		{model.TypeJobStarted, nil, model.StateWIP, true},
		{model.TypeJobUnblocked, nil, model.StateWIP, true},
		{model.TypeJobBlocked, nil, model.StateHoldNC, true},
		{model.TypeJobHold, nil, model.StateHoldNC, true},
		{model.TypeJobCompleted, map[string]any{"good_quantity": 5.0}, model.StateCompleted, true},
		{model.TypeJobCompleted, map[string]any{"good_quantity": 0.0}, model.StateScrap, true},
		{model.TypeJobCompleted, nil, model.StateCompleted, true},
		{model.TypeCycleStart, nil, "", false},
		{model.TypeCycleCompleted, nil, "", false},
		{model.TypeInspectionPassed, nil, "", false},
		{model.TypeInspectionFailed, nil, "", false},
		{model.TypeShiftHandoff, nil, "", false},
		{model.TypeMaintenancePing, nil, "", false},
		{model.TypeSensorGlitch, nil, "", false},
		{model.TypeMaterialLotScan, nil, "", false},
	}
	for _, tt := range tests {
		if got, ok := order.NextState(model.Event{Type: tt.typ, Metadata: tt.meta}); got != tt.want || ok != tt.wantOK {
			t.Errorf("NextState(%s) = %q,%v want %q,%v", tt.typ, got, ok, tt.want, tt.wantOK)
		}
	}
}

type fixture struct {
	t   *testing.T
	db  *datastore.DB
	svc order.Service
}

func newFixture(t *testing.T) *fixture {
	return &fixture{t: t, db: testdb.New(t, "order"), svc: order.NewService()}
}

func ev(xid string, typ model.EventType, ts time.Time) model.Event {
	return model.Event{XID: xid, Type: typ, Timestamp: ts, JobID: "job_1", PartID: "part_1", CustomerID: "cust_1",
		MachineID: "press_01", Quantity: 10, Metadata: map[string]any{}, Raw: []byte(`{}`), Hash: "h_" + xid}
}

func jobCreated(xid string, ts time.Time) model.Event {
	e := ev(xid, model.TypeJobCreated, ts)
	due := time.Date(2026, 7, 12, 19, 31, 27, 0, time.UTC)
	qty, price := 182.0, 147.53
	e.MachineID, e.TargetDueAt, e.TargetQuantity, e.UnitPriceEstimate = "", &due, &qty, &price
	e.Customer = model.Customer{Priority: "high", Facility: "la_01"}
	return e
}

// apply runs the order part of ingesting one line, in its own transaction.
func (f *fixture) apply(e model.Event) (inserted bool, faults []model.Fault) {
	f.t.Helper()
	err := f.db.InTx(context.Background(), pgx.TxOptions{}, func(tx pgx.Tx) error {
		rc := reqctx.New(context.Background(), "req", nil, nil).WithTx(tx)
		cu, err := customer.NewService().FindOrCreate(rc, e.CustomerID, "test")
		if err != nil {
			return err
		}
		pa, err := part.NewService().FindOrCreate(rc, e.PartID, "", nil, "test")
		if err != nil {
			return err
		}
		o, err := f.svc.Lock(rc, e.JobID, cu, pa, "test")
		if err != nil {
			return err
		}
		eventID := "et_" + string(e.Type)
		ins, _, err := f.svc.RecordEvent(rc, o, eventID, nil, e, "test")
		if err != nil || !ins {
			inserted = ins
			return err
		}
		inserted = true
		faults, err = f.svc.Apply(rc, o, e, eventID, cu, pa)
		return err
	})
	if err != nil {
		f.t.Fatalf("apply %s: %v", e.XID, err)
	}
	return inserted, faults
}

func (f *fixture) get(job string) model.OrderView {
	f.t.Helper()
	var o model.OrderView
	err := f.db.InTx(context.Background(), pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		o, err = f.svc.Get(reqctx.New(context.Background(), "req", nil, nil).WithTx(tx), job)
		return err
	})
	if err != nil {
		f.t.Fatalf("get %s: %v", job, err)
	}
	return o
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestJobCreated(t *testing.T) {
	f := newFixture(t)
	f.apply(jobCreated("evt_1", at(0)))
	o := f.get("job_1")
	if str(o.State) != "WIP" || str(o.LastEvent) != "job_created" || o.TargetQuantity == nil || *o.TargetQuantity != 182 || o.TargetDue == nil {
		t.Fatalf("order = %+v", o)
	}
	var meta map[string]any
	if err := json.Unmarshal(o.Metadata, &meta); err != nil || meta["priority"] != "high" || meta["facility"] != "la_01" {
		t.Fatalf("metadata = %s", o.Metadata)
	}
	if len(o.Events) != 1 {
		t.Fatalf("history = %d", len(o.Events))
	}
}

func TestOrphanThenJobCreated(t *testing.T) {
	f := newFixture(t)
	f.apply(ev("evt_2", model.TypeToolReady, at(10)))
	if o := f.get("job_1"); str(o.State) != "WIP" || o.TargetQuantity != nil {
		t.Fatalf("after orphan: %+v", o)
	}
	f.apply(jobCreated("evt_1", at(0)))
	if o := f.get("job_1"); str(o.State) != "WIP" || str(o.LastEvent) != "tool_ready" || o.TargetQuantity == nil {
		t.Fatalf("after job_created: %+v", o)
	}
}

func TestLateEventDoesNotMoveState(t *testing.T) {
	f := newFixture(t)
	completed := ev("evt_2", model.TypeJobCompleted, at(20))
	completed.Metadata = map[string]any{"good_quantity": 9.0}
	f.apply(completed)
	f.apply(ev("evt_1", model.TypeJobBlocked, at(10)))
	o := f.get("job_1")
	if str(o.State) != "COMPLETED" || str(o.LastEvent) != "job_completed" || len(o.Events) != 2 {
		t.Fatalf("order = %+v", o)
	}
}

func TestInformationalEventDoesNotMoveState(t *testing.T) {
	f := newFixture(t)
	f.apply(ev("evt_1", model.TypeJobBlocked, at(0)))
	f.apply(ev("evt_2", model.TypeShiftHandoff, at(5)))
	if o := f.get("job_1"); str(o.State) != "HOLD_NC" || str(o.LastEvent) != "job_blocked" {
		t.Fatalf("order = %+v", o)
	}
}

func TestRecordEventDuplicate(t *testing.T) {
	f := newFixture(t)
	if ins, _ := f.apply(ev("evt_1", model.TypeToolReady, at(0))); !ins {
		t.Fatal("first insert should succeed")
	}
	if ins, _ := f.apply(ev("evt_1", model.TypeToolReady, at(0))); ins {
		t.Fatal("second insert of same xid must report not inserted")
	}
	if o := f.get("job_1"); len(o.Events) != 1 {
		t.Fatalf("history = %d", len(o.Events))
	}
}

func TestPartMismatch(t *testing.T) {
	f := newFixture(t)
	f.apply(jobCreated("evt_1", at(0)))
	other := ev("evt_2", model.TypeToolReady, at(5))
	other.PartID = "part_other"
	if _, faults := f.apply(other); len(faults) != 1 || faults[0].Code != errorhandler.CodePartMismatch {
		t.Fatalf("faults = %v", faults)
	}
	blank := ev("evt_3", model.TypeToolReady, at(6))
	blank.PartID, blank.CustomerID = "", ""
	if _, faults := f.apply(blank); len(faults) != 0 {
		t.Fatalf("faults = %v", faults)
	}
}

func TestGetOrderNotFound(t *testing.T) {
	f := newFixture(t)
	err := f.db.InTx(context.Background(), pgx.TxOptions{}, func(tx pgx.Tx) error {
		_, err := f.svc.Get(reqctx.New(context.Background(), "r", nil, nil).WithTx(tx), "job_missing")
		return err
	})
	if !errors.Is(err, errorhandler.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if code, msg := errorhandler.Classify(err); code != errorhandler.CodeNotFound || msg != "order not found" {
		t.Fatalf("classified as %s %q, want MES-REQ-004 \"order not found\" (unchanged from MES-1)", code, msg)
	}
}

func TestGetOrderComponents(t *testing.T) {
	f := newFixture(t)
	f.apply(jobCreated("evt_1", at(0)))
	o := f.get("job_1")
	// Insert two cycles for one component directly (cycle owns that table; this is test setup).
	_, err := f.db.Pool.Exec(context.Background(), `
		INSERT INTO cycle (id, cycle_id, order_id, component_part_id, status, created_by)
		SELECT 'c' || n, 'cyc_' || n, mo.id, p.id, s, 'test'
		FROM manufacturing_order mo, part p, (VALUES (1, 'passed'), (2, 'failed')) v(n, s)
		WHERE mo.source_id = 'job_1' AND p.source_id = 'part_1'`)
	if err != nil {
		t.Fatal(err)
	}
	o = f.get("job_1")
	if len(o.Components) != 1 || o.Components[0].ComponentID != "part_1" || o.Components[0].Passed != 1 || o.Components[0].Failed != 1 {
		t.Fatalf("components = %+v", o.Components)
	}
}

func TestOrderJSONKeys(t *testing.T) {
	b, err := json.Marshal(model.OrderView{})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	want := "[components customer_id events job_id last_event last_event_at metadata part_id state target_due target_quantity unit_price_estimate]"
	if fmt.Sprint(got) != want {
		t.Fatalf("keys = %v", got)
	}
}
