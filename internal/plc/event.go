// Package plc parses and validates PLC events. It does no I/O.
package plc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// EventType is a name from the event registry.
type EventType string

// The registered event types. PLCs cannot add to this list.
const (
	TypeJobCreated       EventType = "job_created"
	TypeToolReady        EventType = "tool_ready"
	TypeJobStarted       EventType = "job_started"
	TypeCycleStart       EventType = "cycle_start"
	TypeCycleCompleted   EventType = "cycle_completed"
	TypeInspectionPassed EventType = "inspection_passed"
	TypeInspectionFailed EventType = "inspection_failed"
	TypeJobBlocked       EventType = "job_blocked"
	TypeJobUnblocked     EventType = "job_unblocked"
	TypeJobHold          EventType = "job_hold"
	TypeJobCompleted     EventType = "job_completed"
	TypeShiftHandoff     EventType = "shift_handoff"
	TypeMaintenancePing  EventType = "maintenance_ping"
	TypeSensorGlitch     EventType = "sensor_glitch"
	TypeMaterialLotScan  EventType = "material_lot_scan"
)

// MaxIDLength bounds every identifier a PLC sends; longer values can't be
// indexed by Postgres and are rejected rather than failing the batch.
const MaxIDLength = 128

// nulEscape is a JSON-escaped NUL, which Postgres text and jsonb reject.
var nulEscape = []byte(`\u0000`)

// UnknownMachine replaces a null machine_id on event types that need one.
const UnknownMachine = "unknown"

// DefaultTypes returns the registry seed, in a stable order.
func DefaultTypes() []EventType {
	return []EventType{
		TypeJobCreated, TypeToolReady, TypeJobStarted, TypeCycleStart, TypeCycleCompleted,
		TypeInspectionPassed, TypeInspectionFailed, TypeJobBlocked, TypeJobUnblocked,
		TypeJobHold, TypeJobCompleted, TypeShiftHandoff, TypeMaintenancePing,
		TypeSensorGlitch, TypeMaterialLotScan,
	}
}

// machineTypes are the event types a PLC on a machine emits; null machine_id
// on them is a soft fault.
var machineTypes = map[EventType]bool{
	TypeToolReady: true, TypeJobStarted: true, TypeCycleStart: true, TypeCycleCompleted: true,
	TypeInspectionPassed: true, TypeInspectionFailed: true, TypeJobBlocked: true,
	TypeJobUnblocked: true, TypeSensorGlitch: true, TypeMaterialLotScan: true,
}

// Registry is the set of event types the service accepts.
type Registry map[EventType]struct{}

// Customer is the customer block a PLC sends.
type Customer struct {
	Priority string `json:"priority"`
	Facility string `json:"facility"`
}

// Event is one validated PLC line.
type Event struct {
	XID               string
	Timestamp         time.Time // UTC
	State             string    // as sent by the PLC; never drives order state
	ActorID           string
	Type              EventType
	JobID             string
	PartID            string
	CustomerID        string
	Material          string
	Customer          Customer
	MachineID         string // "" when not sent on a non-machine type
	Quantity          float64
	TargetDueAt       *time.Time
	TargetQuantity    *float64
	UnitPriceEstimate *float64
	CycleID           string
	ComponentID       string
	CycleTimeSeconds  *float64
	Metadata          map[string]any
	Raw               []byte // compacted JSON
	Hash              string // hex sha256 of Raw
}

type rawEvent struct {
	XID            *string        `json:"xid"`
	Timestamp      *string        `json:"timestamp"`
	State          string         `json:"state"`
	ActorID        string         `json:"actor_id"`
	EventType      *string        `json:"event_type"`
	JobID          *string        `json:"job_id"`
	PartID         string         `json:"part_id"`
	CustomerID     string         `json:"customer_id"`
	Customer       Customer       `json:"customer"`
	MachineID      *string        `json:"machine_id"`
	Material       string         `json:"material"`
	Quantity       *float64       `json:"quantity"`
	TargetDueAt    *string        `json:"target_due_at"`
	TargetQuantity *float64       `json:"target_quantity"`
	Metadata       map[string]any `json:"metadata"`
}

// Parse decodes and validates one PLC line. A hard fault is returned as *Error;
// soft faults found here are returned alongside the accepted event.
func Parse(line []byte, reg Registry) (Event, []Fault, error) {
	if !utf8.Valid(line) {
		return Event{}, nil, &Error{Code: CodeMalformedJSON, Err: errors.New("invalid UTF-8")}
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, line); err != nil {
		return Event{}, nil, &Error{Code: CodeMalformedJSON, Err: err}
	}
	if bytes.Contains(compact.Bytes(), nulEscape) {
		return Event{}, nil, &Error{Code: CodeInvalidValue, Err: errors.New("NUL character in a string")}
	}
	var r rawEvent
	if err := json.Unmarshal(compact.Bytes(), &r); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) {
			return Event{}, nil, &Error{Code: CodeInvalidType, Field: te.Field, Err: err}
		}
		return Event{}, nil, &Error{Code: CodeMalformedJSON, Err: err}
	}

	for _, req := range []struct {
		name string
		v    *string
	}{{"xid", r.XID}, {"timestamp", r.Timestamp}, {"event_type", r.EventType}, {"job_id", r.JobID}} {
		if req.v == nil || *req.v == "" {
			return Event{}, nil, &Error{Code: CodeMissingField, Field: req.name}
		}
	}

	ts, err := parseTime(*r.Timestamp)
	if err != nil {
		return Event{}, nil, &Error{Code: CodeInvalidTimestamp, Field: "timestamp", Err: err}
	}
	typ := EventType(*r.EventType)
	if _, ok := reg[typ]; !ok {
		return Event{}, nil, &Error{Code: CodeUnknownEventType, Field: "event_type", Err: errors.New(string(typ))}
	}

	e := Event{
		XID: *r.XID, Timestamp: ts, State: r.State, ActorID: r.ActorID, Type: typ,
		JobID: *r.JobID, PartID: r.PartID, CustomerID: r.CustomerID, Material: r.Material,
		Customer: r.Customer, TargetQuantity: r.TargetQuantity, Metadata: r.Metadata,
		Raw: compact.Bytes(),
	}
	sum := sha256.Sum256(e.Raw)
	e.Hash = hex.EncodeToString(sum[:])

	if r.Quantity != nil {
		if *r.Quantity < 0 {
			return Event{}, nil, &Error{Code: CodeNegativeQuantity, Field: "quantity"}
		}
		e.Quantity = *r.Quantity
	}
	if r.TargetDueAt != nil {
		due, err := parseTime(*r.TargetDueAt)
		if err != nil {
			return Event{}, nil, &Error{Code: CodeInvalidTimestamp, Field: "target_due_at", Err: err}
		}
		e.TargetDueAt = &due
	}
	if e.UnitPriceEstimate, err = metaNumber(r.Metadata, "unit_price_estimate"); err != nil {
		return Event{}, nil, err
	}

	if typ == TypeCycleStart || typ == TypeCycleCompleted {
		if e.CycleID, err = metaString(r.Metadata, "cycle_id"); err != nil {
			return Event{}, nil, err
		}
		if e.ComponentID, err = metaString(r.Metadata, "component_id"); err != nil {
			return Event{}, nil, err
		}
		if e.CycleTimeSeconds, err = metaNumber(r.Metadata, "cycle_time_seconds"); err != nil {
			return Event{}, nil, err
		}
	}

	for _, id := range []struct{ field, v string }{
		{"xid", e.XID}, {"job_id", e.JobID}, {"part_id", e.PartID}, {"customer_id", e.CustomerID},
		{"actor_id", e.ActorID}, {"metadata.cycle_id", e.CycleID}, {"metadata.component_id", e.ComponentID},
	} {
		if len(id.v) > MaxIDLength {
			return Event{}, nil, &Error{Code: CodeInvalidValue, Field: id.field, Err: fmt.Errorf("longer than %d bytes", MaxIDLength)}
		}
	}
	if r.MachineID != nil && len(*r.MachineID) > MaxIDLength {
		return Event{}, nil, &Error{Code: CodeInvalidValue, Field: "machine_id", Err: fmt.Errorf("longer than %d bytes", MaxIDLength)}
	}

	var faults []Fault
	switch {
	case r.MachineID != nil && *r.MachineID != "":
		e.MachineID = *r.MachineID
	case machineTypes[typ]:
		e.MachineID = UnknownMachine
		faults = append(faults, Fault{Code: CodeMachineIDMissing, Detail: string(typ) + " sent without machine_id"})
	}
	return e, faults, nil
}

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

// metaString returns a required non-empty string from metadata.
func metaString(m map[string]any, key string) (string, error) {
	field := "metadata." + key
	v, ok := m[key]
	if !ok || v == nil {
		return "", &Error{Code: CodeMissingField, Field: field}
	}
	s, ok := v.(string)
	if !ok {
		return "", &Error{Code: CodeInvalidType, Field: field}
	}
	if s == "" {
		return "", &Error{Code: CodeMissingField, Field: field}
	}
	return s, nil
}

// metaNumber returns an optional number from metadata.
func metaNumber(m map[string]any, key string) (*float64, error) {
	v, ok := m[key]
	if !ok || v == nil {
		return nil, nil
	}
	f, ok := v.(float64)
	if !ok {
		return nil, &Error{Code: CodeInvalidType, Field: "metadata." + key}
	}
	return &f, nil
}
