package plcevent_test

import (
	"context"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"

	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ptapayan9/dataset/api/design/actor"
	"github.com/ptapayan9/dataset/api/design/customer"
	"github.com/ptapayan9/dataset/api/design/event"
	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/api/quality/fault"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"

	"github.com/ptapayan9/dataset/api/execution/plcevent"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/model"
)

// Short names keep the moved table readable.
type (
	Code  = errorhandler.Code
	Event = model.Event
	Fault = model.Fault
)

const (
	CodeMalformedJSON    = errorhandler.CodeMalformedJSON
	CodeMissingField     = errorhandler.CodeMissingField
	CodeInvalidType      = errorhandler.CodeInvalidType
	CodeNegativeQuantity = errorhandler.CodeNegativeQuantity
	CodeInvalidTimestamp = errorhandler.CodeInvalidTimestamp
	CodeUnknownEventType = errorhandler.CodeUnknownEventType
	CodeInvalidValue     = errorhandler.CodeInvalidValue
	CodeMachineIDMissing = errorhandler.CodeMachineIDMissing
	UnknownMachine       = model.UnknownMachine
)

func testRegistry() model.Registry {
	reg := model.Registry{}
	for _, t := range []model.EventType{model.TypeJobCreated, model.TypeToolReady, model.TypeJobStarted, model.TypeCycleStart,
		model.TypeCycleCompleted, model.TypeJobBlocked, model.TypeJobCompleted, model.TypeShiftHandoff, model.TypeSensorGlitch} {
		reg[t] = struct{}{}
	}
	return reg
}

// line builds a valid event JSON with the given overrides spliced in as raw
// `"key":value` fragments replacing the defaults.
func line(overrides map[string]string) []byte {
	fields := []struct{ k, v string }{
		{"xid", `"evt_000001"`},
		{"timestamp", `"2026-07-03T13:41:56Z"`},
		{"state", `"WIP"`},
		{"actor_id", `"ptapayan"`},
		{"event_type", `"cycle_start"`},
		{"job_id", `"job_0080"`},
		{"part_id", `"part_1015"`},
		{"customer", `{"priority":"normal","facility":"la_01"}`},
		{"customer_id", `"cust_nimbus"`},
		{"machine_id", `"press_04"`},
		{"material", `"carbon_fiber_epoxy"`},
		{"quantity", `182`},
		{"metadata", `{"cycle_id":"cyc_1","component_id":"part_1015-c01"}`},
	}
	var parts []string
	for _, f := range fields {
		v, ok := overrides[f.k]
		if !ok {
			v = f.v
		}
		if v == "-" { // drop the field
			continue
		}
		parts = append(parts, `"`+f.k+`":`+v)
	}
	return []byte("{" + strings.Join(parts, ",") + "}")
}

func TestParse(t *testing.T) {
	reg := testRegistry()
	tests := []struct {
		name      string
		in        []byte
		wantCode  Code
		wantField string
		check     func(t *testing.T, e Event, faults []Fault)
	}{
		{name: "valid_cycle_start", in: line(nil), check: func(t *testing.T, e Event, f []Fault) {
			if e.CycleID != "cyc_1" || e.ComponentID != "part_1015-c01" {
				t.Fatalf("cycle/component = %q/%q", e.CycleID, e.ComponentID)
			}
			if e.Customer.Facility != "la_01" || e.Type != "cycle_start" || len(f) != 0 {
				t.Fatalf("unexpected %+v faults=%v", e, f)
			}
		}},
		{name: "malformed", in: []byte(`{"xid":`), wantCode: CodeMalformedJSON},
		{name: "missing_xid", in: line(map[string]string{"xid": "-"}), wantCode: CodeMissingField, wantField: "xid"},
		{name: "missing_job_id", in: line(map[string]string{"job_id": "-"}), wantCode: CodeMissingField, wantField: "job_id"},
		{name: "quantity_string", in: line(map[string]string{"quantity": `"7"`}), wantCode: CodeInvalidType, wantField: "quantity"},
		{name: "negative_quantity", in: line(map[string]string{"quantity": `-1`}), wantCode: CodeNegativeQuantity},
		{name: "bad_timestamp", in: line(map[string]string{"timestamp": `"2026-13-01"`}), wantCode: CodeInvalidTimestamp},
		{name: "unknown_type", in: line(map[string]string{"event_type": `"cycle_paused"`}), wantCode: CodeUnknownEventType},
		{name: "cycle_without_cycle_id", in: line(map[string]string{"metadata": `{"component_id":"c"}`}), wantCode: CodeMissingField, wantField: "metadata.cycle_id"},
		{name: "cycle_without_component", in: line(map[string]string{"metadata": `{"cycle_id":"c"}`}), wantCode: CodeMissingField, wantField: "metadata.component_id"},
		{name: "nul_in_string", in: line(map[string]string{"metadata": `{"cycle_id":"c","component_id":"p","note":"x\u0000y"}`}), wantCode: CodeInvalidValue},
		{name: "invalid_utf8", in: append(line(map[string]string{"material": `"`}), []byte("\xff\"}")...), wantCode: CodeMalformedJSON},
		{name: "xid_too_long", in: line(map[string]string{"xid": `"` + strings.Repeat("x", 200) + `"`}), wantCode: CodeInvalidValue, wantField: "xid"},
		{name: "component_too_long", in: line(map[string]string{"metadata": `{"cycle_id":"c","component_id":"` + strings.Repeat("p", 200) + `"}`}), wantCode: CodeInvalidValue, wantField: "metadata.component_id"},
		{name: "decimal_quantity", in: line(map[string]string{"quantity": `12.5`}), check: func(t *testing.T, e Event, _ []Fault) {
			if e.Quantity != 12.5 {
				t.Fatalf("quantity = %v", e.Quantity)
			}
		}},
		{name: "offset_timestamp", in: line(map[string]string{"timestamp": `"2026-07-03T13:41:56.250+02:00"`}), check: func(t *testing.T, e Event, _ []Fault) {
			want := time.Date(2026, 7, 3, 11, 41, 56, 250_000_000, time.UTC)
			if !e.Timestamp.Equal(want) || e.Timestamp.Location() != time.UTC {
				t.Fatalf("timestamp = %v", e.Timestamp)
			}
		}},
		{name: "null_machine_on_machine_type", in: line(map[string]string{"machine_id": `null`}), check: func(t *testing.T, e Event, f []Fault) {
			if e.MachineID != UnknownMachine {
				t.Fatalf("machine = %q", e.MachineID)
			}
			if len(f) != 1 || f[0].Code != CodeMachineIDMissing {
				t.Fatalf("faults = %v", f)
			}
		}},
		{name: "null_machine_on_job_created", in: line(map[string]string{"machine_id": `null`, "event_type": `"job_created"`, "metadata": `{}`}), check: func(t *testing.T, e Event, f []Fault) {
			if e.MachineID != "" || len(f) != 0 {
				t.Fatalf("machine = %q faults = %v", e.MachineID, f)
			}
		}},
		{name: "job_created_targets", in: line(map[string]string{"event_type": `"job_created"`, "metadata": `{"unit_price_estimate":147.53}`, "quantity": `182`}), check: func(t *testing.T, e Event, _ []Fault) {
			if e.UnitPriceEstimate == nil || *e.UnitPriceEstimate != 147.53 {
				t.Fatalf("unit price = %v", e.UnitPriceEstimate)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, faults, err := plcevent.Parse(tt.in, reg)
			if tt.wantCode != "" {
				var pe *errorhandler.Error
				if !errors.As(err, &pe) {
					t.Fatalf("err = %v, want *Error with code %s", err, tt.wantCode)
				}
				if pe.Code != tt.wantCode {
					t.Fatalf("code = %s, want %s", pe.Code, tt.wantCode)
				}
				if tt.wantField != "" && pe.Field != tt.wantField {
					t.Fatalf("field = %q, want %q", pe.Field, tt.wantField)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			tt.check(t, e, faults)
		})
	}
}

func TestParseTargetsAndHash(t *testing.T) {
	reg := testRegistry()
	in := []byte(`{"xid":"evt_1","timestamp":"2026-07-03T13:41:56Z","event_type":"job_created","job_id":"job_1","target_due_at":"2026-07-12T19:31:27Z","target_quantity":182,"metadata":{}}`)
	spaced := []byte(`{ "xid": "evt_1", "timestamp": "2026-07-03T13:41:56Z", "event_type": "job_created", "job_id": "job_1", "target_due_at": "2026-07-12T19:31:27Z", "target_quantity": 182, "metadata": {} }`)
	a, _, err := plcevent.Parse(in, reg)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := plcevent.Parse(spaced, reg)
	if err != nil {
		t.Fatal(err)
	}
	if a.Hash == "" || a.Hash != b.Hash {
		t.Fatalf("hash %q vs %q", a.Hash, b.Hash)
	}
	if a.TargetDueAt == nil || a.TargetQuantity == nil || *a.TargetQuantity != 182 {
		t.Fatalf("targets = %v %v", a.TargetDueAt, a.TargetQuantity)
	}
	c, _, _ := plcevent.Parse(line(map[string]string{"quantity": "183"}), reg)
	d, _, _ := plcevent.Parse(line(nil), reg)
	if c.Hash == d.Hash {
		t.Fatal("different payloads must hash differently")
	}
}

type ingestFixture struct {
	t   *testing.T
	db  *datastore.DB
	svc plcevent.Service
	rec *ingestRecorder
	tr  *fakeTracer
}

type fakeTracer struct {
	mu     sync.Mutex
	traces []model.Trace
}

func (f *fakeTracer) Record(t model.Trace) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.traces = append(f.traces, t)
}

type ingestRecorder struct {
	mu     sync.Mutex
	calls  []model.IngestResponse
	stages map[string]int
}

func (r *ingestRecorder) ObserveStage(stage string, _ time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stages == nil {
		r.stages = map[string]int{}
	}
	r.stages[stage]++
}

func (r *ingestRecorder) ObserveIngest(resp model.IngestResponse) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, resp)
}

func newIngest(t *testing.T) *ingestFixture {
	db := testdb.New(t, "plcevent")
	events, err := event.NewService(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	parts := part.NewService()
	seedMaster(t, db, []string{"cust_x"}, map[string][]string{"part_x": {"part_x-c01"}})
	rec := &ingestRecorder{}
	tr := &fakeTracer{}
	svc := plcevent.NewService(db, events, customer.NewService(), parts, actor.NewService(), order.NewService(),
		cycle.NewService(parts, model.Window{Min: 5 * time.Minute, Max: 15 * time.Minute}), fault.NewService(db), rec, tr)
	return &ingestFixture{t: t, db: db, svc: svc, rec: rec, tr: tr}
}

func (f *ingestFixture) ingest(lines ...string) model.IngestResponse {
	f.t.Helper()
	resp, err := f.svc.Ingest(reqctx.New(context.Background(), "req_t", nil, nil), []byte(strings.Join(lines, "\n")), true)
	if err != nil {
		f.t.Fatalf("ingest: %v", err)
	}
	return resp
}

func (f *ingestFixture) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func evLine(xid, typ, job string, minute int, extra string) string {
	ts := time.Date(2026, 7, 3, 12, minute, 0, 0, time.UTC).Format(time.RFC3339)
	return fmt.Sprintf(`{"xid":%q,"timestamp":%q,"event_type":%q,"job_id":%q,"customer_id":"cust_x","part_id":"part_x","machine_id":"press_01","quantity":1%s}`,
		xid, ts, typ, job, extra)
}

func TestIngestSummaryAndLineNumbers(t *testing.T) {
	f := newIngest(t)
	body := []string{"", evLine("A", "tool_ready", "job_1", 0, ""), "", evLine("B", "tool_ready", "job_1", 1, ""), evLine("A", "tool_ready", "job_1", 0, ""), `{"xid":`}
	resp := f.ingest(body...)
	if resp.Accepted != 2 || resp.Duplicates != 1 || len(resp.Rejected) != 1 || resp.Rejected[0].Line != 6 || resp.Rejected[0].Code != CodeMalformedJSON {
		t.Fatalf("resp = %+v", resp)
	}
	if resp.RequestID != "req_t" {
		t.Fatalf("request id = %q", resp.RequestID)
	}
	if len(f.rec.calls) != 1 || f.rec.calls[0].Accepted != 2 || f.rec.calls[0].Duplicates != 1 {
		t.Fatalf("metrics saw %+v", f.rec.calls)
	}
	// 4 non-blank lines are parsed; the 3 that parse are stored (one turns out a duplicate).
	if f.rec.stages["parse"] != 4 || f.rec.stages["store"] != 3 {
		t.Fatalf("stages = %v", f.rec.stages)
	}
}

func TestIngestRejectedLineKeepsXID(t *testing.T) {
	f := newIngest(t)
	resp := f.ingest(`{"xid":"evt_bad","timestamp":"2026-07-03T13:41:56Z","event_type":"cycle_paused","job_id":"job_1"}`)
	if len(resp.Rejected) != 1 || resp.Rejected[0].XID != "evt_bad" || resp.Rejected[0].Code != CodeUnknownEventType {
		t.Fatalf("rejected = %+v", resp.Rejected)
	}
	if n := f.count(`SELECT count(*) FROM ingest_fault WHERE source_id = 'evt_bad'`); n != 1 {
		t.Fatalf("fault rows = %d", n)
	}
}

func TestIngestRecordsSoftFaults(t *testing.T) {
	f := newIngest(t)
	resp := f.ingest(strings.Replace(evLine("e1", "tool_ready", "job_1", 0, ""), `"machine_id":"press_01"`, `"machine_id":null`, 1))
	if resp.Accepted != 1 || resp.SoftFaults != 1 {
		t.Fatalf("resp = %+v", resp)
	}
	if n := f.count(`SELECT count(*) FROM ingest_fault WHERE code = 'MES-PLC-101'`); n != 1 {
		t.Fatalf("fault rows = %d", n)
	}
}

func TestIngestBadLineMidBatchKeepsOthers(t *testing.T) {
	f := newIngest(t)
	resp := f.ingest(evLine("A", "tool_ready", "job_1", 0, ""), evLine("A", "tool_ready", "job_1", 0, `,"metadata":{"x":1}`), evLine("C", "job_started", "job_1", 2, ""))
	if resp.Accepted != 2 || len(resp.Rejected) != 1 || resp.Rejected[0].Line != 2 || resp.Rejected[0].Code != "MES-PLC-008" {
		t.Fatalf("resp = %+v", resp)
	}
	if n := f.count(`SELECT count(*) FROM manufacturing_order_event`); n != 2 {
		t.Fatalf("history rows = %d", n)
	}
}

func TestIngestCycleEndToEnd(t *testing.T) {
	f := newIngest(t)
	meta := func(extra string) string {
		return `,"metadata":{"cycle_id":"cyc_1","component_id":"part_x-c01"` + extra + `}`
	}
	resp := f.ingest(evLine("s", "cycle_start", "job_1", 0, meta("")), evLine("c", "cycle_completed", "job_1", 12, meta(`,"cycle_time_seconds":720`)))
	if resp.Accepted != 2 || resp.SoftFaults != 0 {
		t.Fatalf("resp = %+v", resp)
	}
	if n := f.count(`SELECT count(*) FROM cycle WHERE status = 'passed' AND duration_seconds = 720`); n != 1 {
		t.Fatalf("passed cycles = %d", n)
	}
}

func TestIngestConcurrentSameJob(t *testing.T) {
	f := newIngest(t)
	types := []string{"tool_ready", "job_started", "job_blocked", "job_unblocked", "inspection_passed", "shift_handoff"}
	const n = 50
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l := evLine(fmt.Sprintf("evt_c%03d", i), types[i%len(types)], "job_9999", i, "")
			if i == 25 {
				l = evLine("evt_c025", "job_created", "job_9999", i, `,"target_quantity":182`)
			}
			if _, err := f.svc.Ingest(reqctx.New(context.Background(), "r", nil, nil), []byte(l), false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for sql, want := range map[string]int{
		`SELECT count(*) FROM manufacturing_order WHERE source_id = 'job_9999'`:                                           1,
		`SELECT count(*) FROM customer WHERE source_id = 'cust_x'`:                                                        1,
		`SELECT count(*) FROM part WHERE source_id = 'part_x'`:                                                            1,
		`SELECT count(*) FROM manufacturing_order_event`:                                                                  n,
		`SELECT count(*) FROM manufacturing_order WHERE target_quantity = 182 AND last_event_at = '2026-07-03T12:49:00Z'`: 1,
	} {
		if got := f.count(sql); got != want {
			t.Errorf("%s = %d, want %d", sql, got, want)
		}
	}
}

// seedMaster loads customers, parts and their components (master data).
func seedMaster(t *testing.T, db *datastore.DB, customers []string, parts map[string][]string) {
	t.Helper()
	err := db.InTx(context.Background(), pgx.TxOptions{}, func(tx pgx.Tx) error {
		rc := reqctx.New(context.Background(), "seed", nil, nil).WithTx(tx)
		for _, c := range customers {
			if _, err := customer.NewService().FindOrCreate(rc, c, "test"); err != nil {
				return err
			}
		}
		for p, comps := range parts {
			parent, err := part.NewService().FindOrCreate(rc, p, "carbon", nil, "test")
			if err != nil {
				return err
			}
			for _, c := range comps {
				if _, err := part.NewService().FindOrCreate(rc, c, "carbon", parent, "test"); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIngestRejectsUnknownMasterData(t *testing.T) {
	f := newIngest(t)
	cycle := `,"metadata":{"cycle_id":"cyc_u","component_id":"part_x-c99"}`
	resp := f.ingest(
		strings.Replace(evLine("u1", "tool_ready", "job_1", 0, ""), `"part_x"`, `"part_9999"`, 1),
		strings.Replace(evLine("u2", "tool_ready", "job_1", 1, ""), `"cust_x"`, `"cust_ghost"`, 1),
		evLine("u3", "cycle_start", "job_1", 2, cycle),
		evLine("ok", "tool_ready", "job_1", 3, ""),
	)
	want := []string{"MES-PLC-010", "MES-PLC-011", "MES-PLC-012"}
	if resp.Accepted != 1 || len(resp.Rejected) != 3 {
		t.Fatalf("resp = %+v", resp)
	}
	for i, r := range resp.Rejected {
		if string(r.Code) != want[i] || r.Line != i+1 {
			t.Errorf("rejected[%d] = %+v, want %s on line %d", i, r, want[i], i+1)
		}
	}
	for sql, n := range map[string]int{
		`SELECT count(*) FROM manufacturing_order_event`:                                              1,
		`SELECT count(*) FROM part WHERE source_id = 'part_9999'`:                                     0,
		`SELECT count(*) FROM customer WHERE source_id = 'cust_ghost'`:                                0,
		`SELECT count(*) FROM part WHERE source_id = 'part_x-c99'`:                                    0,
		`SELECT count(*) FROM ingest_fault WHERE code IN ('MES-PLC-010','MES-PLC-011','MES-PLC-012')`: 3,
	} {
		if got := f.count(sql); got != n {
			t.Errorf("%s = %d, want %d", sql, got, n)
		}
	}
}

func TestIngestTracesEveryLine(t *testing.T) {
	f := newIngest(t)
	rc := reqctx.New(context.Background(), "req_tr", nil, nil)
	rc.RunID = "run_1"
	body := strings.Join([]string{
		evLine("ok1", "tool_ready", "job_1", 0, ""),
		evLine("ok1", "tool_ready", "job_1", 0, ""),
		`{"xid":"bad1","timestamp":`,
		strings.Replace(evLine("up1", "tool_ready", "job_1", 1, ""), `"part_x"`, `"part_9999"`, 1),
	}, "\n")
	if _, err := f.svc.Ingest(rc, []byte(body), true); err != nil {
		t.Fatal(err)
	}
	if len(f.tr.traces) != 4 {
		t.Fatalf("traces = %d, want one per non-blank line", len(f.tr.traces))
	}
	want := []struct{ xid, status, code string }{
		{"ok1", "accepted", ""}, {"ok1", "duplicate", ""}, {"bad1", "rejected", "MES-PLC-001"}, {"up1", "rejected", "MES-PLC-010"},
	}
	for i, w := range want {
		tr := f.tr.traces[i]
		if tr.XID != w.xid || tr.Status != w.status || tr.Code != w.code || tr.Line != i+1 || tr.RequestID != "req_tr" || tr.RunID != "run_1" {
			t.Errorf("trace %d = %+v, want %+v", i, tr, w)
		}
		if tr.Payload == "" || tr.DurationUs <= 0 || tr.ID == "" {
			t.Errorf("trace %d missing payload/duration/id", i)
		}
	}
	names := map[string]model.Span{}
	for _, s := range f.tr.traces[0].Spans {
		names[s.Name] = s
	}
	for _, n := range []string{"parse", "store.transaction", "lookup.customer", "lookup.part", "order.lock", "order.record_event", "order.apply"} {
		if _, ok := names[n]; !ok {
			t.Errorf("accepted trace lacks span %q (has %v)", n, f.tr.traces[0].Spans)
		}
	}
	if ok := f.tr.traces[0]; ok.JobID != "job_1" || ok.PartID != "part_x" || ok.MachineID != "press_01" || ok.EventType != "tool_ready" {
		t.Errorf("identity = %+v", ok)
	}
	var lookup *model.Span
	for i, s := range f.tr.traces[3].Spans {
		if s.Name == "lookup.part" {
			lookup = &f.tr.traces[3].Spans[i]
		}
	}
	if lookup == nil || lookup.Status != "error" || !strings.Contains(lookup.Error, "part_9999") {
		t.Errorf("unknown-part trace should show a failed lookup.part span: %+v", f.tr.traces[3].Spans)
	}
}

func TestAcceptedTraceCarriesSoftFaultCode(t *testing.T) {
	f := newIngest(t)
	f.ingest(strings.Replace(evLine("soft1", "tool_ready", "job_1", 0, ""), `"machine_id":"press_01"`, `"machine_id":null`, 1))
	if len(f.tr.traces) != 1 {
		t.Fatalf("traces = %d", len(f.tr.traces))
	}
	tr := f.tr.traces[0]
	if tr.Status != "accepted" || tr.Code != "MES-PLC-101" || len(tr.SoftFaults) != 1 || tr.Message == "" {
		t.Fatalf("trace = %+v (want accepted, code of the soft fault, so it is findable by code)", tr)
	}
}
