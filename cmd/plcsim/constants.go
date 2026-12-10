package main

import "time"

// Ingest endpoint and the two body formats it accepts (design §6).
const (
	eventsPath        = "/v1/plc/events"
	masterPath        = "/v1/master"
	runIDHeader       = "X-Run-ID"
	tokenEnv          = "MES_INGEST_TOKEN" // same variable the server reads
	contentTypeJSON   = "application/json"
	contentTypeNDJSON = "application/x-ndjson"
)

// Flag defaults.
const (
	defaultURL           = "http://localhost:8080"
	defaultTimeout       = 10 * time.Second
	defaultBatchSize     = 50
	defaultCycleDuration = 10 * time.Minute
)

// Identifiers the simulator fills in when the caller does not.
const (
	xidPrefix     = "evt_"
	cycleIDPrefix = "cyc_"
	idRandomBytes = 8
	defaultActor  = "admin"
	// mesLane collects replay lines with no machine_id (MES-side events).
	mesLane = "mes"
)

// maxLineBytes bounds one NDJSON line read during replay.
const maxLineBytes = 1 << 20

// Event types the simulator builds itself.
const (
	eventCycleStart     = "cycle_start"
	eventCycleCompleted = "cycle_completed"
)

// Metadata keys used on cycle events (design §5).
const (
	metaCycleID          = "cycle_id"
	metaComponentID      = "component_id"
	metaCycleTimeSeconds = "cycle_time_seconds"
)

// registeredEventTypes is the fixed registry the service seeds (design §4):
// the 14 types in the source data plus cycle_start.
var registeredEventTypes = []string{
	"cycle_completed",
	"cycle_start",
	"inspection_failed",
	"inspection_passed",
	"job_blocked",
	"job_completed",
	"job_created",
	"job_hold",
	"job_started",
	"job_unblocked",
	"maintenance_ping",
	"material_lot_scan",
	"sensor_glitch",
	"shift_handoff",
	"tool_ready",
}
