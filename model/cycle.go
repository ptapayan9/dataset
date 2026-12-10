package model

import (
	"encoding/json"
	"time"
)

// CycleStatus is the outcome of one component cycle.
type CycleStatus string

const (
	CycleOpen         CycleStatus = "open"
	CycleMissingStart CycleStatus = "missing_start"
	CyclePassed       CycleStatus = "passed"
	CycleFailed       CycleStatus = "failed"
)

// Window is the expected cycle duration range, inclusive.
type Window struct {
	Min, Max time.Duration
}

// Summary is the cycle pass/fail overview for the page.
type Summary struct {
	Total        int              `json:"total"`
	Passed       int              `json:"passed"`
	Failed       int              `json:"failed"`
	Open         int              `json:"open"`
	MissingStart int              `json:"missing_start"`
	PassRate     float64          `json:"pass_rate"` // passed / (passed + failed)
	Machines     []MachineSummary `json:"machines"`
}

// MachineSummary is one machine's cycle counts and durations.
type MachineSummary struct {
	MachineID    string  `json:"machine_id"`
	Passed       int     `json:"passed"`
	Failed       int     `json:"failed"`
	Open         int     `json:"open"`
	MissingStart int     `json:"missing_start"`
	AvgSeconds   float64 `json:"avg_seconds"`
	P95Seconds   float64 `json:"p95_seconds"`
}

// CycleFilter selects cycles; empty fields match everything.
type CycleFilter struct {
	Status, MachineID, JobID, ComponentID, Cursor string
	Limit                                         int
}

// CyclePage is one page of cycles; NextCursor is empty on the last page.
type CyclePage struct {
	Cycles     []Cycle `json:"cycles"`
	NextCursor string  `json:"next_cursor"`
}

// Cycle is one component cycle as shown on the page.
type Cycle struct {
	CycleID          string          `json:"cycle_id"`
	JobID            string          `json:"job_id"`
	ComponentID      string          `json:"component_id"`
	MachineID        string          `json:"machine_id"`
	Status           string          `json:"status"`
	StartedAt        *time.Time      `json:"started_at" extensions:"x-nullable"`
	CompletedAt      *time.Time      `json:"completed_at" extensions:"x-nullable"`
	DurationSeconds  *int            `json:"duration_seconds" extensions:"x-nullable"`
	DeviationSeconds *int            `json:"deviation_seconds" extensions:"x-nullable"`
	Quantity         *float64        `json:"quantity" extensions:"x-nullable"`
	Failure          json.RawMessage `json:"failure" swaggertype:"object" extensions:"x-nullable"`
}
