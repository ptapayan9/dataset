// Package model holds plain data structs shared across packages: no logic,
// no imports of api/.
package model

import "time"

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
// indexed by Postgres and are rejected (or truncated when stored as evidence).
const MaxIDLength = 128

// UnknownMachine replaces a null machine_id on event types that need one.
const UnknownMachine = "unknown"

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
