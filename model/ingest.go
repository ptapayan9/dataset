package model

import "github.com/ptapayan9/dataset/lib/errorhandler"

// Outcome is what happened to an accepted (non-rejected) line.
type Outcome string

const (
	OutcomeAccepted  Outcome = "accepted"
	OutcomeDuplicate Outcome = "duplicate"
)

// LineResult reports an ingested line and every soft fault recorded for it.
type LineResult struct {
	Outcome Outcome
	Faults  []Fault
}

// IngestResponse summarises one ingest request. Partial success is a 200.
type IngestResponse struct {
	RequestID  string         `json:"request_id"`
	Accepted   int            `json:"accepted"`
	Duplicates int            `json:"duplicates"`
	SoftFaults int            `json:"soft_faults"`
	Rejected   []RejectedLine `json:"rejected"`
}

// RejectedLine identifies a hard-faulted line by its 1-based line number in the body.
type RejectedLine struct {
	Line int               `json:"line"`
	XID  string            `json:"xid,omitempty"`
	Code errorhandler.Code `json:"code"`
}
