package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"
)

// Event is one PLC line in the shape the ingest service accepts (design §5).
// MachineID is a pointer so an absent machine is sent as JSON null, which the
// service records as a machine_id_missing soft fault.
type Event struct {
	XID        string         `json:"xid"`
	Timestamp  string         `json:"timestamp"`
	ActorID    string         `json:"actor_id,omitempty"`
	EventType  string         `json:"event_type"`
	JobID      string         `json:"job_id"`
	PartID     string         `json:"part_id,omitempty"`
	CustomerID string         `json:"customer_id,omitempty"`
	MachineID  *string        `json:"machine_id"`
	Material   string         `json:"material,omitempty"`
	Quantity   float64        `json:"quantity"`
	Metadata   map[string]any `json:"metadata,omitempty"`
}

// sendOptions are the `send` flags.
type sendOptions struct {
	eventType string
	xid       string
	job       string
	part      string
	customer  string
	machine   string
	material  string
	qty       float64
	actor     string
	meta      string
	time      string
}

// buildEvent validates opts and returns the event to send. now is used when
// opts.time is empty.
func buildEvent(opts sendOptions, now time.Time) (Event, error) {
	if !slices.Contains(registeredEventTypes, opts.eventType) {
		return Event{}, fmt.Errorf("%w: %q (want one of %v)", errUnknownEventType, opts.eventType, registeredEventTypes)
	}
	if opts.job == "" {
		return Event{}, fmt.Errorf("%w: -job", errMissingFlag)
	}

	ts := now
	if opts.time != "" {
		parsed, err := time.Parse(time.RFC3339, opts.time)
		if err != nil {
			return Event{}, fmt.Errorf("%w: -time must be RFC 3339: %w", errInvalidFlag, err)
		}
		ts = parsed
	}

	var meta map[string]any
	if opts.meta != "" {
		if err := json.Unmarshal([]byte(opts.meta), &meta); err != nil {
			return Event{}, fmt.Errorf("%w: -meta must be a JSON object: %w", errInvalidFlag, err)
		}
	}

	xid := opts.xid
	if xid == "" {
		xid = newID(xidPrefix)
	}

	return Event{
		XID:        xid,
		Timestamp:  ts.UTC().Format(time.RFC3339),
		ActorID:    actorFor(opts.actor, opts.machine),
		EventType:  opts.eventType,
		JobID:      opts.job,
		PartID:     opts.part,
		CustomerID: opts.customer,
		MachineID:  optional(opts.machine),
		Material:   opts.material,
		Quantity:   opts.qty,
		Metadata:   meta,
	}, nil
}

// cycleOptions are the `cycle` flags.
type cycleOptions struct {
	job       string
	part      string
	machine   string
	component string
	duration  time.Duration
	qty       float64
	reverse   bool
}

// buildCycle returns the cycle_start and cycle_completed events for one
// component run that finished at end, in send order. Both share one cycle_id;
// the quantity is reported on completion only.
func buildCycle(opts cycleOptions, end time.Time) ([]Event, error) {
	if opts.job == "" {
		return nil, fmt.Errorf("%w: -job", errMissingFlag)
	}
	if opts.component == "" {
		return nil, fmt.Errorf("%w: -component", errMissingFlag)
	}
	if opts.duration <= 0 {
		return nil, fmt.Errorf("%w: -duration must be positive", errInvalidFlag)
	}

	cycleMeta := map[string]any{
		metaCycleID:     newID(cycleIDPrefix),
		metaComponentID: opts.component,
	}
	base := Event{
		ActorID:   actorFor("", opts.machine),
		JobID:     opts.job,
		PartID:    opts.part,
		MachineID: optional(opts.machine),
	}

	start := base
	start.XID = newID(xidPrefix)
	start.EventType = eventCycleStart
	start.Timestamp = end.Add(-opts.duration).UTC().Format(time.RFC3339)
	start.Metadata = maps.Clone(cycleMeta)

	done := base
	done.XID = newID(xidPrefix)
	done.EventType = eventCycleCompleted
	done.Timestamp = end.UTC().Format(time.RFC3339)
	done.Quantity = opts.qty
	done.Metadata = maps.Clone(cycleMeta)
	done.Metadata[metaCycleTimeSeconds] = int64(math.Round(opts.duration.Seconds()))

	if opts.reverse {
		return []Event{done, start}, nil
	}
	return []Event{start, done}, nil
}

// actorFor mirrors the dataset rule: the operator if given, else the machine,
// else admin.
func actorFor(actor, machine string) string {
	switch {
	case actor != "":
		return actor
	case machine != "":
		return machine
	default:
		return defaultActor
	}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// newID returns prefix followed by random hex, unique for simulation purposes.
func newID(prefix string) string {
	b := make([]byte, idRandomBytes)
	_, _ = rand.Read(b) // crypto/rand.Read never returns an error (Go 1.24+).
	return prefix + hex.EncodeToString(b)
}
