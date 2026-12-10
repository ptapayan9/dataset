package plc

import "fmt"

// Code is a stable, documented error/fault code. Codes are part of the API:
// they appear in responses, logs and the ingest_fault table.
type Code string

// Hard faults: the line is rejected and nothing but an ingest_fault row is written.
const (
	CodeMalformedJSON     Code = "MES-PLC-001"
	CodeMissingField      Code = "MES-PLC-002"
	CodeInvalidType       Code = "MES-PLC-003"
	CodeNegativeQuantity  Code = "MES-PLC-004"
	CodeInvalidTimestamp  Code = "MES-PLC-005"
	CodeUnknownEventType  Code = "MES-PLC-006"
	CodeDuplicateConflict Code = "MES-PLC-008"
	CodeInvalidValue      Code = "MES-PLC-009" // NUL characters or over-long identifiers Postgres can't store
)

// Soft faults: the line is accepted with a fallback and the fault is recorded.
const (
	CodeMachineIDMissing  Code = "MES-PLC-101"
	CodePartMismatch      Code = "MES-PLC-102"
	CodeCustomerMismatch  Code = "MES-PLC-103"
	CodeCycleTimeMismatch Code = "MES-PLC-104"
)

// Request-level failures.
const (
	CodeBodyTooLarge           Code = "MES-REQ-001"
	CodeUnsupportedContentType Code = "MES-REQ-002"
	CodeInvalidQuery           Code = "MES-REQ-003"
	CodeNotFound               Code = "MES-REQ-004"
	CodeDBUnavailable          Code = "MES-DB-001"
)

// Error is a hard fault on one PLC line.
type Error struct {
	Code  Code
	Field string
	Err   error
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("plc: %s", e.Code)
	if e.Field != "" {
		msg += " field " + e.Field
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }

// Fault is a soft fault: recorded, but the line is still accepted.
type Fault struct {
	Code   Code   `json:"code"`
	Detail string `json:"detail"`
}
