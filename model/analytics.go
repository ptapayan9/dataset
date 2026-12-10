package model

import "time"

// Latency is a set of latency quantiles in milliseconds.
type Latency struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
}

// EventTotals counts PLC lines by outcome since the service started.
type EventTotals struct {
	Accepted   int64 `json:"accepted"`
	Duplicates int64 `json:"duplicates"`
	Rejected   int64 `json:"rejected"`
	SoftFaults int64 `json:"soft_faults"`
}

// ServiceMetrics is the MES service's own health, from its in-process metrics.
type ServiceMetrics struct {
	UptimeSeconds     float64     `json:"uptime_seconds"`
	RequestsTotal     int64       `json:"requests_total"`
	RequestsPerSecond float64     `json:"requests_per_second"`
	EventsPerSecond   float64     `json:"events_per_second"`
	ErrorRate         float64     `json:"error_rate"` // share of responses that were 5xx
	IngestLatencyMs   Latency     `json:"ingest_latency_ms"`
	ReadLatencyMs     Latency     `json:"read_latency_ms"`
	Events            EventTotals `json:"events"`
}

// ShopFloor is what the cycles say about the floor as a whole.
type ShopFloor struct {
	Cycles      int              `json:"cycles"`
	PassRate    float64          `json:"pass_rate"`
	CycleTimeS  Latency          `json:"cycle_time_seconds"` // p50/p95/p99 of completed cycles, in seconds
	TopReasons  []ReasonCount    `json:"top_reasons"`
	WorstPress  []MachineFailure `json:"worst_presses"`
	ToolChanges []ToolDelay      `json:"tool_changes"`
	TopAlarms   []AlarmCount     `json:"top_alarms"`
	PhaseTotals []PhaseTotal     `json:"phase_totals"`
}

// ReasonCount is how often a failure reason occurred and its average overrun.
type ReasonCount struct {
	ReasonCode        string  `json:"reason_code"`
	Count             int     `json:"count"`
	AvgOverrunSeconds float64 `json:"avg_overrun_seconds"`
}

// MachineFailure ranks a press by failed cycles.
type MachineFailure struct {
	MachineID         string  `json:"machine_id"`
	Failed            int     `json:"failed"`
	PassRate          float64 `json:"pass_rate"`
	AvgOverrunSeconds float64 `json:"avg_overrun_seconds"`
}

// ToolDelay is time lost changing away from a tool.
type ToolDelay struct {
	ToolID           string  `json:"tool_id"`
	Changes          int     `json:"changes"`
	TotalSeconds     int     `json:"total_seconds"`
	AvgWaitSeconds   float64 `json:"avg_wait_seconds"`
	BrokenOrWornRate float64 `json:"broken_or_worn_rate"`
}

// AlarmCount is how often a PLC alarm code was raised.
type AlarmCount struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Count   int    `json:"count"`
}

// PhaseTotal is total time spent in a phase across failed cycles.
type PhaseTotal struct {
	Phase        string `json:"phase"`
	TotalSeconds int    `json:"total_seconds"`
}

// JobAnalytics is the drill-down for one job (order).
type JobAnalytics struct {
	JobID       string             `json:"job_id"`
	State       *string            `json:"state" extensions:"x-nullable"`
	PartID      *string            `json:"part_id" extensions:"x-nullable"`
	CustomerID  *string            `json:"customer_id" extensions:"x-nullable"`
	Cycles      int                `json:"cycles"`
	Passed      int                `json:"passed"`
	Failed      int                `json:"failed"`
	PassRate    float64            `json:"pass_rate"`
	CycleTimeS  Latency            `json:"cycle_time_seconds"`
	Timeline    []CyclePoint       `json:"timeline"`
	Components  []ComponentSummary `json:"components"`
	PhaseTotals []PhaseTotal       `json:"phase_totals"`
	TopAlarms   []AlarmCount       `json:"top_alarms"`
	ToolChanges []ToolDelay        `json:"tool_changes"`
	Machines    []string           `json:"machines"`
}

// CyclePoint is one completed cycle on a job's timeline.
type CyclePoint struct {
	CycleID         string    `json:"cycle_id"`
	CompletedAt     time.Time `json:"completed_at"`
	DurationSeconds int       `json:"duration_seconds"`
	Status          string    `json:"status"`
	MachineID       string    `json:"machine_id"`
	ComponentID     string    `json:"component_id"`
}
