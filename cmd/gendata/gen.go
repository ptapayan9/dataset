package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/model"
)

// The expected cycle window the dummy data is judged against (spec: 5–15 min).
var cycleWindow = model.Window{Min: 5 * time.Minute, Max: 15 * time.Minute}

const (
	defaultActor       = "admin"
	startSuffix        = "_s"
	cycleIDPrefix      = "cyc_"
	minComponents      = 3
	componentSpread    = 4 // parts get minComponents .. minComponents+componentSpread-1 components
	maxScanLineBytes   = 1 << 20
	dominantWeightMin  = 3.0
	dominantWeightSpan = 3.0
	minorWeightMin     = 0.2
)

// failureBuckets are where a failed cycle's time went, in output order.
var failureBuckets = []string{"setup", "material_wait", "tool_change", "cure", "operator_wait"}

// Expected is what the service should hold after ingesting the generated file
// (duplicates removed, first copy kept).
type Expected struct {
	Lines           int            `json:"lines"`
	Cycles          int            `json:"cycles"`
	Passed          int            `json:"passed"`
	Failed          int            `json:"failed"`
	DuplicateLines  int            `json:"duplicate_lines"` // byte-identical repeats → "duplicate"
	ConflictLines   int            `json:"conflict_lines"`  // same xid, different payload → rejected
	MaxDriftSeconds map[string]int `json:"max_drift_seconds"`
	// Master is the reference data the lines refer to (written to its own file).
	Master model.MasterData `json:"-"`
	// Faults is what replaying the fault file should produce (its own file).
	Faults FaultExpectation `json:"-"`
}

type srcEvent struct {
	EventID    string         `json:"event_id"`
	Timestamp  time.Time      `json:"timestamp"`
	EventType  string         `json:"event_type"`
	JobID      string         `json:"job_id"`
	PartID     string         `json:"part_id"`
	CustomerID string         `json:"customer_id"`
	MachineID  *string        `json:"machine_id"`
	Material   string         `json:"material"`
	Quantity   json.Number    `json:"quantity"`
	Metadata   map[string]any `json:"metadata"`

	index int
	raw   []byte
}

type outCustomer struct {
	Priority string `json:"priority,omitempty"`
	Facility string `json:"facility,omitempty"`
}

// outEvent is the dataset.json shape (spec §5). Field order is the output order.
type outEvent struct {
	XID            string         `json:"xid"`
	Timestamp      string         `json:"timestamp"`
	State          string         `json:"state,omitempty"`
	ActorID        string         `json:"actor_id"`
	EventType      string         `json:"event_type"`
	JobID          string         `json:"job_id"`
	PartID         string         `json:"part_id"`
	Customer       *outCustomer   `json:"customer,omitempty"`
	CustomerID     string         `json:"customer_id"`
	MachineID      *string        `json:"machine_id"`
	Material       string         `json:"material"`
	Quantity       json.Number    `json:"quantity"`
	TargetDueAt    any            `json:"target_due_at,omitempty"`
	TargetQuantity any            `json:"target_quantity,omitempty"`
	Metadata       map[string]any `json:"metadata"`
}

type span struct{ start, end time.Time }

type stateChange struct {
	at    time.Time
	index int
	state model.OrderState
}

type outLine struct {
	at  time.Time
	key int // keeps file order on equal timestamps; a cycle_start sorts just before its completion
	ev  outEvent
}

// Generate reads the original event file and writes the v2 dummy dataset.
func Generate(in io.Reader, out io.Writer, seed int64) (Expected, error) {
	events, err := readEvents(in)
	if err != nil {
		return Expected{}, err
	}

	exp := Expected{MaxDriftSeconds: map[string]int{}}
	first := map[string]*srcEvent{}
	for i := range events {
		e := &events[i]
		f, seen := first[e.EventID]
		if !seen {
			first[e.EventID] = e
			continue
		}
		if bytes.Equal(f.raw, e.raw) {
			exp.DuplicateLines++
		} else {
			exp.ConflictLines++
		}
		if e.EventType == string(model.TypeCycleCompleted) {
			exp.DuplicateLines++ // its generated start is identical to the first copy's
		}
	}

	spans := layoutCycles(events, first, &exp)
	states := stateTimeline(events, first)

	var lines []outLine
	for i := range events {
		e := &events[i]
		f := first[e.EventID]
		at := e.Timestamp
		if e.EventType == string(model.TypeCycleCompleted) {
			sp := spans[e.EventID]
			at = sp.end
			start := buildStart(f, sp.start, states)
			lines = append(lines, outLine{at: sp.start, key: 2*e.index - 1, ev: start})
		}
		lines = append(lines, outLine{at: at, key: 2 * e.index, ev: buildEvent(e, at, states, seed)})
	}
	sort.SliceStable(lines, func(a, b int) bool {
		if !lines[a].at.Equal(lines[b].at) {
			return lines[a].at.Before(lines[b].at)
		}
		return lines[a].key < lines[b].key
	})

	w := bufio.NewWriter(out)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, l := range lines {
		if err := enc.Encode(l.ev); err != nil {
			return Expected{}, fmt.Errorf("gendata: write %s: %w", l.ev.XID, err)
		}
	}
	if err := w.Flush(); err != nil {
		return Expected{}, fmt.Errorf("gendata: flush: %w", err)
	}
	exp.Lines = len(lines)
	exp.Master = masterData(events)
	return exp, nil
}

func readEvents(in io.Reader) ([]srcEvent, error) {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), maxScanLineBytes)
	var events []srcEvent
	for lineNo := 1; sc.Scan(); lineNo++ {
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue
		}
		var e srcEvent
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&e); err != nil {
			return nil, fmt.Errorf("gendata: line %d: %w", lineNo, err)
		}
		e.index = len(events)
		e.raw = append([]byte(nil), raw...)
		events = append(events, e)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("gendata: read: %w", err)
	}
	return events, nil
}

// masterData lists every customer and part the events use, with each part's
// full component set (the components componentID can pick), sorted.
func masterData(events []srcEvent) model.MasterData {
	customers := map[string]bool{}
	materials := map[string]string{}
	for i := range events {
		e := &events[i]
		if e.CustomerID != "" {
			customers[e.CustomerID] = true
		}
		if e.PartID != "" && materials[e.PartID] == "" {
			materials[e.PartID] = e.Material
		}
	}
	md := model.MasterData{Customers: make([]string, 0, len(customers)), Parts: make([]model.MasterPart, 0, len(materials))}
	for c := range customers {
		md.Customers = append(md.Customers, c)
	}
	sort.Strings(md.Customers)
	for p, mat := range materials {
		n := minComponents + int(fnv32(p)%componentSpread)
		comps := make([]string, 0, n)
		for i := 1; i <= n; i++ {
			comps = append(comps, fmt.Sprintf("%s-c%02d", p, i))
		}
		md.Parts = append(md.Parts, model.MasterPart{PartID: p, Material: mat, Components: comps})
	}
	sort.Slice(md.Parts, func(a, b int) bool { return md.Parts[a].PartID < md.Parts[b].PartID })
	return md
}

// layoutCycles runs each machine one cycle at a time: cycles keep their
// duration and original order, and a cycle that would start before the
// previous one ended is pushed back to start when it ends.
func layoutCycles(events []srcEvent, first map[string]*srcEvent, exp *Expected) map[string]span {
	perMachine := map[string][]*srcEvent{}
	for i := range events {
		e := &events[i]
		if e.EventType != string(model.TypeCycleCompleted) || first[e.EventID] != e {
			continue
		}
		perMachine[machineKey(e)] = append(perMachine[machineKey(e)], e)
	}
	spans := map[string]span{}
	for machine, cycles := range perMachine {
		sort.SliceStable(cycles, func(a, b int) bool { return cycles[a].Timestamp.Before(cycles[b].Timestamp) })
		var prevEnd time.Time
		for _, c := range cycles {
			d := cycleTime(c)
			start := c.Timestamp.Add(-d)
			if start.Before(prevEnd) {
				start = prevEnd
			}
			sp := span{start: start, end: start.Add(d)}
			spans[c.EventID] = sp
			prevEnd = sp.end
			if drift := int(sp.end.Sub(c.Timestamp).Seconds()); drift > exp.MaxDriftSeconds[machine] {
				exp.MaxDriftSeconds[machine] = drift
			}
			exp.Cycles++
			if status, _ := cycle.Evaluate(&sp.start, &sp.end, cycleWindow); status == model.CyclePassed {
				exp.Passed++
			} else {
				exp.Failed++
			}
		}
	}
	return spans
}

// stateTimeline returns, per job, the order-state changes in time order,
// applied the same way the service does.
func stateTimeline(events []srcEvent, first map[string]*srcEvent) map[string][]stateChange {
	timeline := map[string][]stateChange{}
	for i := range events {
		e := &events[i]
		if first[e.EventID] != e {
			continue
		}
		pe := model.Event{Type: model.EventType(e.EventType), Metadata: map[string]any{}}
		if g, ok := e.Metadata["good_quantity"].(json.Number); ok {
			if v, err := g.Float64(); err == nil {
				pe.Metadata["good_quantity"] = v
			}
		}
		if st, ok := order.NextState(pe); ok {
			timeline[e.JobID] = append(timeline[e.JobID], stateChange{at: e.Timestamp, index: e.index, state: st})
		}
	}
	for _, changes := range timeline {
		sort.SliceStable(changes, func(a, b int) bool { return changes[a].at.Before(changes[b].at) })
	}
	return timeline
}

func stateAt(states map[string][]stateChange, job string, at time.Time) string {
	var st model.OrderState
	for _, c := range states[job] {
		if c.at.After(at) {
			break
		}
		st = c.state
	}
	return string(st)
}

func buildEvent(e *srcEvent, at time.Time, states map[string][]stateChange, seed int64) outEvent {
	meta := map[string]any{}
	for k, v := range e.Metadata {
		switch k {
		case "facility", "priority", "target_due_at", "target_quantity":
		default:
			meta[k] = v
		}
	}
	ev := baseEvent(e, e.EventID, at, states)
	ev.Quantity = e.Quantity
	ev.TargetDueAt = e.Metadata["target_due_at"]
	ev.TargetQuantity = e.Metadata["target_quantity"]
	if p, _ := e.Metadata["priority"].(string); p != "" {
		if ev.Customer == nil {
			ev.Customer = &outCustomer{}
		}
		ev.Customer.Priority = p
	}
	if e.EventType == string(model.TypeCycleCompleted) {
		meta["cycle_id"] = cycleIDPrefix + e.EventID
		meta["component_id"] = componentID(e)
		d := cycleTime(e)
		if d < cycleWindow.Min || d > cycleWindow.Max {
			meta["failure"] = failureBreakdown(e, at, int(d.Seconds()), seed)
		}
	}
	ev.Metadata = meta
	return ev
}

func buildStart(e *srcEvent, at time.Time, states map[string][]stateChange) outEvent {
	ev := baseEvent(e, e.EventID+startSuffix, at, states)
	ev.EventType = string(model.TypeCycleStart)
	ev.Quantity = "0"
	meta := map[string]any{"cycle_id": cycleIDPrefix + e.EventID, "component_id": componentID(e)}
	if tool, ok := e.Metadata["tool_id"]; ok {
		meta["tool_id"] = tool
	}
	ev.Metadata = meta
	return ev
}

func baseEvent(e *srcEvent, xid string, at time.Time, states map[string][]stateChange) outEvent {
	ev := outEvent{
		XID: xid, Timestamp: at.UTC().Format(time.RFC3339), State: stateAt(states, e.JobID, at),
		ActorID: actorFor(e), EventType: e.EventType, JobID: e.JobID, PartID: e.PartID,
		CustomerID: e.CustomerID, MachineID: e.MachineID, Material: e.Material,
	}
	if f, _ := e.Metadata["facility"].(string); f != "" {
		ev.Customer = &outCustomer{Facility: f}
	}
	return ev
}

// actorFor is the operator or inspector when known, else the machine, else admin.
func actorFor(e *srcEvent) string {
	for _, k := range []string{"operator_id", "inspector_id"} {
		if v, _ := e.Metadata[k].(string); v != "" {
			return v
		}
	}
	if e.MachineID != nil && *e.MachineID != "" {
		return *e.MachineID
	}
	return defaultActor
}

func machineKey(e *srcEvent) string {
	if e.MachineID == nil {
		return ""
	}
	return *e.MachineID
}

func cycleTime(e *srcEvent) time.Duration {
	n, _ := e.Metadata["cycle_time_seconds"].(json.Number)
	sec, _ := n.Int64() // every cycle_completed in the source has an integer cycle time
	return time.Duration(sec) * time.Second
}

// componentID picks one of a part's components by hashing the event id, so
// the same component recurs across jobs for that part.
func componentID(e *srcEvent) string {
	n := minComponents + int(fnv32(e.PartID)%componentSpread)
	return fmt.Sprintf("%s-c%02d", e.PartID, int(fnv32(e.EventID)%uint32(n))+1)
}

// failureBreakdown splits a failed cycle's seconds over the buckets; the
// largest bucket names the reason. It also lays the buckets out as contiguous
// phases from the cycle's start, each with the details and alarms a PLC could
// report for that phase. Seeded per event, so output is reproducible.
func failureBreakdown(e *srcEvent, end time.Time, seconds int, seed int64) map[string]any {
	rng := rand.New(rand.NewPCG(uint64(seed), fnv64(e.EventID)))
	dominant := rng.IntN(len(failureBuckets))
	weights := make([]float64, len(failureBuckets))
	var total float64
	for i := range weights {
		if i == dominant {
			weights[i] = dominantWeightMin + rng.Float64()*dominantWeightSpan
		} else {
			weights[i] = minorWeightMin + rng.Float64()
		}
		total += weights[i]
	}
	split := map[string]int{}
	assigned := 0
	for i, b := range failureBuckets {
		if i == dominant {
			continue
		}
		v := int(float64(seconds) * weights[i] / total)
		split[b] = v
		assigned += v
	}
	split[failureBuckets[dominant]] = seconds - assigned

	breakdown := map[string]any{}
	for k, v := range split {
		breakdown[k] = v
	}
	return map[string]any{
		"reason_code":       failureBuckets[dominant] + "_overrun",
		"breakdown_seconds": breakdown,
		"phases":            phases(rng, e, end.Add(-time.Duration(seconds)*time.Second), split, failureBuckets[dominant]),
	}
}

// phaseOrder is the order phases happen in during a cycle.
var phaseOrder = []string{"setup", "tool_change", "material_wait", "cure", "operator_wait"}

// alarmCatalog is what a PLC raises per phase (code, message).
var alarmCatalog = map[string][][2]string{
	"setup":         {{"SU-031", "program revision mismatch"}, {"SU-044", "first-part check out of tolerance"}},
	"tool_change":   {{"TC-204", "tool clamp retry"}, {"TC-311", "tool not staged at crib"}},
	"material_wait": {{"MW-020", "material not staged"}, {"MW-052", "lot on quality hold"}},
	"cure":          {{"CU-118", "temperature below setpoint"}, {"CU-140", "pressure drift"}},
	"operator_wait": {{"OP-005", "no operator logged in"}, {"OP-017", "operator at another station"}},
}

func phases(rng *rand.Rand, e *srcEvent, start time.Time, split map[string]int, dominant string) []any {
	out := make([]any, 0, len(phaseOrder))
	cursor := start
	operator := fmt.Sprintf("op_%02d", 1+rng.IntN(24))
	for _, name := range phaseOrder {
		secs := split[name]
		end := cursor.Add(time.Duration(secs) * time.Second)
		isDominant := name == dominant
		out = append(out, map[string]any{
			"phase":      name,
			"started_at": cursor.UTC().Format(time.RFC3339),
			"ended_at":   end.UTC().Format(time.RFC3339),
			"seconds":    secs,
			"details":    phaseDetails(rng, e, name, cursor, end, secs, isDominant, operator),
			"alarms":     phaseAlarms(rng, name, cursor, secs, isDominant),
		})
		cursor = end
	}
	return out
}

func phaseDetails(rng *rand.Rand, e *srcEvent, name string, start, end time.Time, secs int, dominant bool, operator string) map[string]any {
	pick := func(xs ...string) string { return xs[rng.IntN(len(xs))] }
	share := func(lo, hi float64) int { return int(float64(secs) * (lo + rng.Float64()*(hi-lo))) }
	switch name {
	case "setup":
		check := "pass"
		if dominant && rng.IntN(2) == 0 {
			check = "fail"
		}
		return map[string]any{"program": "P-" + strings.TrimPrefix(e.PartID, "part_") + "-" + fmt.Sprint(1+rng.IntN(9)),
			"operator_id": operator, "first_part_check": check}
	case "tool_change":
		oldTool, _ := e.Metadata["tool_id"].(string)
		if oldTool == "" {
			oldTool = fmt.Sprintf("tool_%02d", 1+rng.IntN(40))
		}
		reason, wait := "planned", share(0.05, 0.2)
		if dominant {
			reason, wait = pick("worn", "broken", "worn"), share(0.4, 0.7)
		}
		return map[string]any{"old_tool": oldTool, "new_tool": fmt.Sprintf("tool_%02d", 1+rng.IntN(40)), "reason": reason,
			"tool_cycles_used": 50 + rng.IntN(550), "tool_wait_seconds": wait}
	case "material_wait":
		return map[string]any{"lot_id": fmt.Sprintf("LOT-%06d", rng.IntN(1_000_000)), "material": e.Material,
			"source":       pick("kitting", "warehouse", "forklift"),
			"requested_at": start.UTC().Format(time.RFC3339), "delivered_at": end.UTC().Format(time.RFC3339)}
	case "cure":
		const setTemp, setPressure = 180.0, 7.0
		drop, pdrop := rng.Float64()*2, rng.Float64()*0.2
		if dominant {
			drop, pdrop = 4+rng.Float64()*8, 0.3+rng.Float64()*0.6
		}
		return map[string]any{"temp_setpoint_c": setTemp, "temp_actual_c": round1(setTemp - drop),
			"pressure_setpoint_bar": setPressure, "pressure_actual_bar": round1(setPressure - pdrop), "ramp_seconds": share(0.2, 0.5)}
	default: // operator_wait
		reason := pick("handoff", "break", "other_station", "training")
		return map[string]any{"operator_id": operator, "shift": shiftAt(start), "reason": reason}
	}
}

func phaseAlarms(rng *rand.Rand, name string, start time.Time, secs int, dominant bool) []any {
	n := 0
	switch {
	case dominant:
		n = 1 + rng.IntN(3)
	case rng.IntN(100) < 15:
		n = 1
	}
	alarms := make([]any, 0, n)
	for range n {
		a := alarmCatalog[name][rng.IntN(len(alarmCatalog[name]))]
		at := start.Add(time.Duration(rng.IntN(max(secs, 1))) * time.Second)
		alarms = append(alarms, map[string]any{"code": a[0], "message": a[1], "at": at.UTC().Format(time.RFC3339)})
	}
	return alarms
}

// shiftAt maps a time to shift A (06–14), B (14–22) or C (22–06) UTC.
func shiftAt(t time.Time) string {
	switch h := t.UTC().Hour(); {
	case h >= 6 && h < 14:
		return "A"
	case h >= 14 && h < 22:
		return "B"
	}
	return "C"
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

func fnv32(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s)) // hash writes never fail
	return h.Sum32()
}

func fnv64(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s)) // hash writes never fail
	return h.Sum64()
}
