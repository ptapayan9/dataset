package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// faultsPerKind is how many lines of each fault the fault file contains.
const faultsPerKind = 3

// FaultExpectation is what replaying the fault file should produce.
type FaultExpectation struct {
	Lines    int            `json:"lines"`
	Accepted int            `json:"accepted"`
	Rejected map[string]int `json:"rejected"` // by code: the line is refused
	Soft     map[string]int `json:"soft"`     // by code: accepted but flagged
}

// GenerateWithFaults is Generate plus a file of deliberately bad PLC lines
// (faultsOut) that reference the same jobs, parts and presses, so tracing
// shows realistic failures. Expected.Faults says what each should produce.
func GenerateWithFaults(in io.Reader, out, faultsOut io.Writer, seed int64) (Expected, error) {
	src, err := io.ReadAll(in)
	if err != nil {
		return Expected{}, fmt.Errorf("gendata: read: %w", err)
	}
	var v2 bytes.Buffer
	exp, err := Generate(bytes.NewReader(src), io.MultiWriter(out, &v2), seed)
	if err != nil {
		return Expected{}, err
	}
	events, err := readEvents(bytes.NewReader(src))
	if err != nil {
		return Expected{}, err
	}
	lines, fe := faultLines(events, v2completions(v2.Bytes()), exp)
	for _, l := range lines {
		if _, err := faultsOut.Write(append(l, '\n')); err != nil {
			return Expected{}, fmt.Errorf("gendata: write faults: %w", err)
		}
	}
	exp.Faults = fe
	return exp, nil
}

type jobRef struct{ job, part, customer, material string }

// v2completions are the generated cycle_completed lines, as the service stores them.
func v2completions(v2 []byte) []map[string]any {
	var out []map[string]any
	for _, l := range bytes.Split(v2, []byte("\n")) {
		if !bytes.Contains(l, []byte(`"cycle_completed"`)) {
			continue
		}
		var m map[string]any
		if json.Unmarshal(l, &m) == nil && m["event_type"] == "cycle_completed" {
			out = append(out, m)
		}
	}
	return out
}

func faultLines(events []srcEvent, completions []map[string]any, exp Expected) ([][]byte, FaultExpectation) {
	fe := FaultExpectation{Rejected: map[string]int{}, Soft: map[string]int{}}
	var jobs []jobRef
	var machines []string
	seenJob, seenMachine := map[string]bool{}, map[string]bool{}
	var last time.Time
	for i := range events {
		e := &events[i]
		if e.Timestamp.After(last) {
			last = e.Timestamp
		}
		if e.EventType == "job_created" && !seenJob[e.JobID] {
			seenJob[e.JobID] = true
			jobs = append(jobs, jobRef{e.JobID, e.PartID, e.CustomerID, e.Material})
		}
		if e.MachineID != nil && !seenMachine[*e.MachineID] {
			seenMachine[*e.MachineID] = true
			machines = append(machines, *e.MachineID)
		}
	}
	sort.Strings(machines)
	if len(jobs) == 0 || len(machines) == 0 || len(completions) == 0 {
		return nil, fe
	}

	var out [][]byte
	ts := last.Add(time.Hour)
	seq := 0
	// base is an informational machine event on a real job: it never moves order state.
	base := func(code string, i int) map[string]any {
		seq++
		j := jobs[i%len(jobs)]
		ts = ts.Add(time.Minute)
		return map[string]any{
			"xid": fmt.Sprintf("flt_%04d_%s", seq, strings.ToLower(strings.TrimPrefix(code, "MES-PLC-"))), "timestamp": ts.UTC().Format(time.RFC3339),
			"event_type": "sensor_glitch", "job_id": j.job, "part_id": j.part, "customer_id": j.customer,
			"machine_id": machines[i%len(machines)], "material": j.material, "quantity": 0,
			"metadata": map[string]any{"signal": "vibration_spike"},
		}
	}
	add := func(v any, code string, soft bool) {
		var b []byte
		if raw, ok := v.(string); ok {
			b = []byte(raw)
		} else {
			b, _ = json.Marshal(v) // maps of strings and numbers always marshal
		}
		out = append(out, b)
		switch {
		case soft:
			fe.Soft[code]++
			fe.Accepted++
		case code == "":
			fe.Accepted++
		default:
			fe.Rejected[code]++
		}
	}
	otherPart := func(j jobRef) string {
		for _, p := range exp.Master.Parts {
			if p.PartID != j.part {
				return p.PartID
			}
		}
		for _, p := range exp.Master.Parts { // only one part: a component is a different master part too
			if p.PartID == j.part && len(p.Components) > 0 {
				return p.Components[0]
			}
		}
		return j.part
	}
	componentOf := func(part string) string {
		for _, p := range exp.Master.Parts {
			if p.PartID == part && len(p.Components) > 0 {
				return p.Components[0]
			}
		}
		return part + "-c01"
	}

	for i := range faultsPerKind {
		// hard faults: rejected, nothing stored
		e := base("MES-PLC-001", i)
		add(fmt.Sprintf(`{"xid":%q,"timestamp":%q,"event_type":"sensor_glitch","job_id":`, e["xid"], e["timestamp"]), "MES-PLC-001", false)
		e = base("MES-PLC-002", i)
		delete(e, "job_id")
		add(e, "MES-PLC-002", false)
		e = base("MES-PLC-003", i)
		e["quantity"] = "7"
		add(e, "MES-PLC-003", false)
		e = base("MES-PLC-004", i)
		e["quantity"] = -5
		add(e, "MES-PLC-004", false)
		e = base("MES-PLC-005", i)
		e["timestamp"] = "2026-13-45T99:00:00Z"
		add(e, "MES-PLC-005", false)
		e = base("MES-PLC-006", i)
		e["event_type"] = "cycle_paused"
		add(e, "MES-PLC-006", false)
		e = base("MES-PLC-009", i)
		e["job_id"] = "job_" + strings.Repeat("9", 200)
		add(e, "MES-PLC-009", false)
		e = base("MES-PLC-010", i)
		e["part_id"] = "part_9999"
		add(e, "MES-PLC-010", false)
		e = base("MES-PLC-011", i)
		e["customer_id"] = "cust_ghost"
		add(e, "MES-PLC-011", false)
		e = base("MES-PLC-012", i)
		e["event_type"] = "cycle_start"
		e["metadata"] = map[string]any{"cycle_id": fmt.Sprintf("cyc_flt_%d", seq), "component_id": e["part_id"].(string) + "-c99"}
		add(e, "MES-PLC-012", false)
		// same xid as a real (generated) completion, different quantity: the first copy is kept
		dup := map[string]any{}
		for k, v := range completions[(i*7919)%len(completions)] {
			dup[k] = v
		}
		dup["quantity"] = 1000 + i
		add(dup, "MES-PLC-008", false)

		// soft faults: accepted with a flag
		e = base("MES-PLC-101", i)
		e["machine_id"] = nil
		add(e, "MES-PLC-101", true)
		e = base("MES-PLC-102", i)
		e["part_id"] = otherPart(jobs[i%len(jobs)])
		add(e, "MES-PLC-102", true)
		// a cycle whose timestamps say 600 s while the PLC reports 720 s
		st := base("MES-PLC-104", i)
		cyc := fmt.Sprintf("cyc_flt_%d", seq)
		comp := componentOf(st["part_id"].(string))
		st["event_type"], st["metadata"] = "cycle_start", map[string]any{"cycle_id": cyc, "component_id": comp}
		add(st, "", false)
		done := base("MES-PLC-104", i)
		done["job_id"], done["part_id"], done["customer_id"], done["machine_id"] = st["job_id"], st["part_id"], st["customer_id"], st["machine_id"]
		startAt, _ := time.Parse(time.RFC3339, st["timestamp"].(string)) // written above in RFC 3339
		done["timestamp"] = startAt.Add(600 * time.Second).UTC().Format(time.RFC3339)
		done["event_type"], done["quantity"] = "cycle_completed", 5
		done["metadata"] = map[string]any{"cycle_id": cyc, "component_id": comp, "cycle_time_seconds": 720}
		add(done, "MES-PLC-104", true)
	}
	fe.Lines = len(out)
	return out, fe
}
