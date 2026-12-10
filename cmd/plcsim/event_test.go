package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func TestBuildEvent(t *testing.T) {
	tests := []struct {
		name    string
		opts    sendOptions
		wantErr error
		check   func(t *testing.T, ev Event)
	}{
		{
			name: "all fields",
			opts: sendOptions{
				eventType: "job_created", xid: "evt_x1", job: "job_0080", part: "part_1015",
				customer: "cust_nimbus", machine: "press_04", material: "carbon_fiber_epoxy",
				qty: 12.5, actor: "ptapayan", meta: `{"tool_id":"tool_25","n":2}`,
				time: "2026-07-03T13:41:56Z",
			},
			check: func(t *testing.T, ev Event) {
				want := `{"xid":"evt_x1","timestamp":"2026-07-03T13:41:56Z","actor_id":"ptapayan","event_type":"job_created","job_id":"job_0080","part_id":"part_1015","customer_id":"cust_nimbus","machine_id":"press_04","material":"carbon_fiber_epoxy","quantity":12.5,"metadata":{"n":2,"tool_id":"tool_25"}}`
				got, err := json.Marshal(ev)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != want {
					t.Errorf("json:\n got %s\nwant %s", got, want)
				}
			},
		},
		{
			name: "defaults",
			opts: sendOptions{eventType: "sensor_glitch", job: "job_1"},
			check: func(t *testing.T, ev Event) {
				if !strings.HasPrefix(ev.XID, xidPrefix) || len(ev.XID) <= len(xidPrefix) {
					t.Errorf("xid = %q, want generated %s… id", ev.XID, xidPrefix)
				}
				if ev.Timestamp != "2026-12-10T12:00:00Z" {
					t.Errorf("timestamp = %q, want now", ev.Timestamp)
				}
				if ev.MachineID != nil {
					t.Errorf("machine_id = %q, want null", *ev.MachineID)
				}
				if ev.ActorID != defaultActor {
					t.Errorf("actor = %q, want %q", ev.ActorID, defaultActor)
				}
				if ev.Metadata != nil {
					t.Errorf("metadata = %v, want none", ev.Metadata)
				}
			},
		},
		{
			name: "actor falls back to machine",
			opts: sendOptions{eventType: "tool_ready", job: "job_1", machine: "tooling_01"},
			check: func(t *testing.T, ev Event) {
				if ev.ActorID != "tooling_01" {
					t.Errorf("actor = %q, want tooling_01", ev.ActorID)
				}
			},
		},
		{name: "unknown type", opts: sendOptions{eventType: "cycle_paused", job: "job_1"}, wantErr: errUnknownEventType},
		{name: "empty type", opts: sendOptions{job: "job_1"}, wantErr: errUnknownEventType},
		{name: "missing job", opts: sendOptions{eventType: "job_started"}, wantErr: errMissingFlag},
		{name: "bad time", opts: sendOptions{eventType: "job_started", job: "j", time: "2026-07-03 13:41"}, wantErr: errInvalidFlag},
		{name: "meta not object", opts: sendOptions{eventType: "job_started", job: "j", meta: `[1,2]`}, wantErr: errInvalidFlag},
		{name: "meta not json", opts: sendOptions{eventType: "job_started", job: "j", meta: `{tool:1}`}, wantErr: errInvalidFlag},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev, err := buildEvent(tt.opts, fixedNow)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.check != nil {
				tt.check(t, ev)
			}
		})
	}
}

func TestBuildEventAcceptsEveryRegisteredType(t *testing.T) {
	if len(registeredEventTypes) != 15 {
		t.Fatalf("registry has %d types, want 15", len(registeredEventTypes))
	}
	for _, typ := range registeredEventTypes {
		if _, err := buildEvent(sendOptions{eventType: typ, job: "job_1"}, fixedNow); err != nil {
			t.Errorf("%s: %v", typ, err)
		}
	}
}

func TestNewIDUnique(t *testing.T) {
	seen := map[string]bool{}
	for range 10_000 {
		id := newID(xidPrefix)
		if seen[id] {
			t.Fatalf("duplicate id %s", id)
		}
		seen[id] = true
	}
}

func TestBuildCycle(t *testing.T) {
	base := cycleOptions{job: "job_0124", part: "part_1020", machine: "press_04", component: "part_1020-c03", duration: 12 * time.Minute, qty: 7}
	tests := []struct {
		name      string
		mutate    func(o *cycleOptions)
		wantOrder []string
		wantErr   error
	}{
		{name: "start then completed", wantOrder: []string{eventCycleStart, eventCycleCompleted}},
		{name: "reverse", mutate: func(o *cycleOptions) { o.reverse = true }, wantOrder: []string{eventCycleCompleted, eventCycleStart}},
		{name: "missing component", mutate: func(o *cycleOptions) { o.component = "" }, wantErr: errMissingFlag},
		{name: "missing job", mutate: func(o *cycleOptions) { o.job = "" }, wantErr: errMissingFlag},
		{name: "zero duration", mutate: func(o *cycleOptions) { o.duration = 0 }, wantErr: errInvalidFlag},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := base
			if tt.mutate != nil {
				tt.mutate(&o)
			}
			events, err := buildCycle(o, fixedNow)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if len(events) != 2 {
				t.Fatalf("got %d events, want 2", len(events))
			}
			for i, want := range tt.wantOrder {
				if events[i].EventType != want {
					t.Errorf("event %d = %s, want %s", i, events[i].EventType, want)
				}
			}

			byType := map[string]Event{}
			for _, ev := range events {
				byType[ev.EventType] = ev
			}
			start, done := byType[eventCycleStart], byType[eventCycleCompleted]
			if start.Metadata[metaCycleID] != done.Metadata[metaCycleID] || !strings.HasPrefix(start.Metadata[metaCycleID].(string), cycleIDPrefix) {
				t.Errorf("cycle ids %v / %v, want one shared %s… id", start.Metadata[metaCycleID], done.Metadata[metaCycleID], cycleIDPrefix)
			}
			if start.XID == done.XID {
				t.Errorf("both events have xid %s", start.XID)
			}
			for _, ev := range events {
				if ev.Metadata[metaComponentID] != "part_1020-c03" {
					t.Errorf("%s component = %v", ev.EventType, ev.Metadata[metaComponentID])
				}
			}
			if start.Timestamp != "2026-12-10T11:48:00Z" || done.Timestamp != "2026-12-10T12:00:00Z" {
				t.Errorf("timestamps start=%s done=%s", start.Timestamp, done.Timestamp)
			}
			if got := done.Metadata[metaCycleTimeSeconds]; got != int64(720) {
				t.Errorf("cycle_time_seconds = %v, want 720", got)
			}
			if _, ok := start.Metadata[metaCycleTimeSeconds]; ok {
				t.Error("cycle_start carries cycle_time_seconds")
			}
			if start.Quantity != 0 || done.Quantity != 7 {
				t.Errorf("quantity start=%v done=%v, want 0 and 7", start.Quantity, done.Quantity)
			}
		})
	}
}
