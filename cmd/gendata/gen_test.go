package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

type genLine struct {
	raw            string
	XID            string         `json:"xid"`
	Timestamp      time.Time      `json:"timestamp"`
	State          string         `json:"state"`
	ActorID        string         `json:"actor_id"`
	EventType      string         `json:"event_type"`
	MachineID      *string        `json:"machine_id"`
	Quantity       float64        `json:"quantity"`
	Customer       map[string]any `json:"customer"`
	TargetDueAt    string         `json:"target_due_at"`
	TargetQuantity *float64       `json:"target_quantity"`
	Metadata       map[string]any `json:"metadata"`
}

func generateSmall(t *testing.T) ([]genLine, Expected, []byte) {
	t.Helper()
	in, err := os.Open("testdata/small.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var out bytes.Buffer
	exp, err := Generate(in, &out, 42)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var lines []genLine
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var g genLine
		if err := json.Unmarshal([]byte(l), &g); err != nil {
			t.Fatalf("bad output line %q: %v", l, err)
		}
		g.raw = l
		lines = append(lines, g)
	}
	return lines, exp, out.Bytes()
}

func byXID(lines []genLine, xid string) []genLine {
	var out []genLine
	for _, l := range lines {
		if l.XID == xid {
			out = append(out, l)
		}
	}
	return out
}

func TestGenerateAddsCycleStarts(t *testing.T) {
	lines, _, _ := generateSmall(t)
	seen := map[string]time.Time{} // cycle_id → start
	for _, l := range lines {
		switch l.EventType {
		case "cycle_start":
			if l.XID[len(l.XID)-2:] != "_s" || l.Metadata["component_id"] == nil {
				t.Fatalf("bad start %s", l.raw)
			}
			seen[l.Metadata["cycle_id"].(string)] = l.Timestamp
		case "cycle_completed":
			cid, _ := l.Metadata["cycle_id"].(string)
			start, ok := seen[cid]
			if !ok {
				t.Fatalf("completion before/without start: %s", l.raw)
			}
			ct := l.Metadata["cycle_time_seconds"].(float64)
			if got := l.Timestamp.Sub(start).Seconds(); got != ct {
				t.Fatalf("%s duration %v != cycle_time %v", cid, got, ct)
			}
			if start := byXID(lines, l.XID+"_s"); len(start) == 0 || start[0].Metadata["component_id"] != l.Metadata["component_id"] {
				t.Fatalf("start/completion component differ for %s", l.XID)
			}
		}
	}
	if len(seen) != 4 {
		t.Fatalf("cycles = %d, want 4", len(seen))
	}
}

func TestGenerateNoOverlapPerMachine(t *testing.T) {
	lines, exp, _ := generateSmall(t)
	type span struct{ start, end time.Time }
	starts := map[string]time.Time{}
	perMachine := map[string][]span{}
	done := map[string]bool{}
	for _, l := range lines {
		cid, _ := l.Metadata["cycle_id"].(string)
		if l.EventType == "cycle_start" {
			starts[cid] = l.Timestamp
		}
		if l.EventType == "cycle_completed" && !done[l.XID] {
			done[l.XID] = true
			perMachine[*l.MachineID] = append(perMachine[*l.MachineID], span{starts[cid], l.Timestamp})
		}
	}
	for m, spans := range perMachine {
		for i := 1; i < len(spans); i++ {
			if spans[i].start.Before(spans[i-1].end) {
				t.Fatalf("%s: cycle %d starts %v before previous ends %v", m, i, spans[i].start, spans[i-1].end)
			}
		}
	}
	// evt_4 (1694 s) originally overlapped evt_3; it must have been pushed later.
	if exp.MaxDriftSeconds["press_01"] <= 0 {
		t.Fatalf("drift = %v", exp.MaxDriftSeconds)
	}
}

func TestGenerateDuplicatesPreserved(t *testing.T) {
	lines, _, _ := generateSmall(t)
	exact := byXID(lines, "evt_4")
	starts := byXID(lines, "evt_4_s")
	if len(exact) != 2 || exact[0].raw != exact[1].raw || len(starts) != 2 || starts[0].raw != starts[1].raw {
		t.Fatalf("exact duplicate not byte-identical: %d %d", len(exact), len(starts))
	}
	conflict := byXID(lines, "evt_6")
	if len(conflict) != 2 || conflict[0].raw == conflict[1].raw || conflict[0].Quantity != 5 {
		t.Fatalf("conflict pair wrong: %+v", conflict)
	}
	if s := byXID(lines, "evt_6_s"); len(s) != 2 || s[0].raw != s[1].raw {
		t.Fatalf("conflict pair's starts should be identical duplicates")
	}
}

func TestGenerateFailureBreakdown(t *testing.T) {
	lines, _, _ := generateSmall(t)
	for _, l := range lines {
		if l.EventType != "cycle_completed" {
			continue
		}
		ct := l.Metadata["cycle_time_seconds"].(float64)
		f, has := l.Metadata["failure"].(map[string]any)
		failed := ct < 300 || ct > 900
		if failed != has {
			t.Fatalf("%s: ct %v failed=%v has failure=%v", l.XID, ct, failed, has)
		}
		if !has {
			continue
		}
		b := f["breakdown_seconds"].(map[string]any)
		var sum, maxV float64
		var maxK string
		for k, v := range b {
			sum += v.(float64)
			if v.(float64) > maxV {
				maxV, maxK = v.(float64), k
			}
		}
		if sum != ct || len(b) != 5 || f["reason_code"] != maxK+"_overrun" {
			t.Fatalf("%s: breakdown %v sum %v reason %v", l.XID, b, sum, f["reason_code"])
		}
	}
}

func TestGenerateShapeAndState(t *testing.T) {
	lines, exp, _ := generateSmall(t)
	jc := byXID(lines, "evt_1")[0]
	if jc.Customer["priority"] != "high" || jc.Customer["facility"] != "la_01" || jc.TargetDueAt != "2026-07-12T19:31:27Z" ||
		jc.TargetQuantity == nil || *jc.TargetQuantity != 20 || jc.State != "WIP" || jc.ActorID != "admin" {
		t.Fatalf("job_created = %s", jc.raw)
	}
	if _, ok := jc.Metadata["target_due_at"]; ok {
		t.Fatal("target_due_at should be lifted out of metadata")
	}
	if js := byXID(lines, "evt_2")[0]; js.ActorID != "op_7" {
		t.Fatalf("job_started actor = %q", js.ActorID)
	}
	if done := byXID(lines, "evt_7")[0]; done.State != "COMPLETED" {
		t.Fatalf("job_completed state = %q", done.State)
	}
	for i := 1; i < len(lines); i++ {
		if lines[i].Timestamp.Before(lines[i-1].Timestamp) {
			t.Fatalf("output not sorted at line %d", i+1)
		}
	}
	want := Expected{Lines: 15, Cycles: 4, Passed: 3, Failed: 1, DuplicateLines: 3, ConflictLines: 1}
	if exp.Lines != want.Lines || exp.Cycles != want.Cycles || exp.Passed != want.Passed || exp.Failed != want.Failed ||
		exp.DuplicateLines != want.DuplicateLines || exp.ConflictLines != want.ConflictLines {
		t.Fatalf("expected = %+v, want %+v", exp, want)
	}
}

func TestGenerateDeterministic(t *testing.T) {
	_, _, a := generateSmall(t)
	_, _, b := generateSmall(t)
	if !bytes.Equal(a, b) {
		t.Fatal("same seed produced different output")
	}
}

func TestGeneratePhaseDetail(t *testing.T) {
	lines, _, _ := generateSmall(t)
	wantDetails := map[string][]string{
		"setup":         {"program", "operator_id", "first_part_check"},
		"tool_change":   {"old_tool", "new_tool", "reason", "tool_cycles_used", "tool_wait_seconds"},
		"material_wait": {"lot_id", "source", "requested_at", "delivered_at"},
		"cure":          {"temp_setpoint_c", "temp_actual_c", "pressure_setpoint_bar", "pressure_actual_bar", "ramp_seconds"},
		"operator_wait": {"operator_id", "shift", "reason"},
	}
	checked := 0
	for _, l := range lines {
		f, ok := l.Metadata["failure"].(map[string]any)
		if !ok {
			continue
		}
		checked++
		phases, _ := f["phases"].([]any)
		if len(phases) != 5 {
			t.Fatalf("%s: %d phases", l.XID, len(phases))
		}
		ct := l.Metadata["cycle_time_seconds"].(float64)
		cursor := l.Timestamp.Add(-time.Duration(ct) * time.Second)
		var sum float64
		order := []string{}
		for _, raw := range phases {
			p := raw.(map[string]any)
			name := p["phase"].(string)
			order = append(order, name)
			start, _ := time.Parse(time.RFC3339, p["started_at"].(string))
			end, _ := time.Parse(time.RFC3339, p["ended_at"].(string))
			if !start.Equal(cursor) || end.Sub(start).Seconds() != p["seconds"].(float64) {
				t.Fatalf("%s %s: phases must be contiguous from cycle start (start %v cursor %v)", l.XID, name, start, cursor)
			}
			cursor = end
			sum += p["seconds"].(float64)
			b := f["breakdown_seconds"].(map[string]any)
			if b[name].(float64) != p["seconds"].(float64) {
				t.Fatalf("%s %s: phase seconds differ from breakdown", l.XID, name)
			}
			d := p["details"].(map[string]any)
			for _, k := range wantDetails[name] {
				if _, ok := d[k]; !ok {
					t.Fatalf("%s %s: missing detail %s", l.XID, name, k)
				}
			}
			if name+"_overrun" == f["reason_code"] && len(p["alarms"].([]any)) == 0 {
				t.Fatalf("%s: dominant phase %s has no alarms", l.XID, name)
			}
		}
		if sum != ct || !cursor.Equal(l.Timestamp) {
			t.Fatalf("%s: phases sum %v, want %v", l.XID, sum, ct)
		}
		if fmt.Sprint(order) != "[setup tool_change material_wait cure operator_wait]" {
			t.Fatalf("%s: phase order %v", l.XID, order)
		}
	}
	if checked == 0 {
		t.Fatal("no failed cycles in fixture")
	}
}

func TestGenerateMasterData(t *testing.T) {
	_, exp, _ := generateSmall(t)
	md := exp.Master
	if len(md.Customers) != 1 || md.Customers[0] != "cust_helix" {
		t.Fatalf("customers = %v", md.Customers)
	}
	if len(md.Parts) != 1 || md.Parts[0].PartID != "part_1020" || md.Parts[0].Material != "phenolic_prepreg" {
		t.Fatalf("parts = %+v", md.Parts)
	}
	// every component a cycle in the output uses must be in the master data
	lines, _, _ := generateSmall(t)
	have := map[string]bool{}
	for _, c := range md.Parts[0].Components {
		have[c] = true
	}
	for _, l := range lines {
		if c, ok := l.Metadata["component_id"].(string); ok && !have[c] {
			t.Fatalf("component %s used but not in master data %v", c, md.Parts[0].Components)
		}
	}
	if n := len(md.Parts[0].Components); n < 3 || n > 6 {
		t.Fatalf("components = %d", n)
	}
}

func TestGenerateFaults(t *testing.T) {
	in, err := os.Open("testdata/small.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var out, faults bytes.Buffer
	exp, err := GenerateWithFaults(in, &out, &faults, 42)
	if err != nil {
		t.Fatal(err)
	}
	f := exp.Faults
	wantHard := []string{"MES-PLC-001", "MES-PLC-002", "MES-PLC-003", "MES-PLC-004", "MES-PLC-005", "MES-PLC-006",
		"MES-PLC-008", "MES-PLC-009", "MES-PLC-010", "MES-PLC-011", "MES-PLC-012"}
	for _, c := range wantHard {
		if f.Rejected[c] == 0 {
			t.Errorf("no %s faults", c)
		}
	}
	for _, c := range []string{"MES-PLC-101", "MES-PLC-102", "MES-PLC-104"} {
		if f.Soft[c] == 0 {
			t.Errorf("no %s soft faults", c)
		}
	}
	lines := strings.Split(strings.TrimSpace(faults.String()), "\n")
	total := 0
	for _, n := range f.Rejected {
		total += n
	}
	if len(lines) != total+f.Accepted || f.Lines != len(lines) {
		t.Fatalf("lines %d, rejected %d + accepted %d (expected.lines %d)", len(lines), total, f.Accepted, f.Lines)
	}
	// fault xids are traceable: all start with flt_ except the deliberate duplicate conflicts,
	// which must be the generated (v2) line with only the quantity changed, so they reach the
	// duplicate check instead of failing validation.
	for _, l := range lines {
		switch {
		case strings.Contains(l, `"flt_`):
		case strings.Contains(l, `"evt_`):
			if !strings.Contains(l, `"cycle_id"`) || !strings.Contains(l, `"component_id"`) || strings.Contains(l, `"event_id"`) {
				t.Fatalf("duplicate-conflict line is not in the v2 shape: %s", l)
			}
		default:
			t.Fatalf("untraceable fault line: %s", l)
		}
	}
}
