// Package errorhandler holds the service's typed error codes and maps them to
// HTTP status in one place.
package errorhandler

import (
	"errors"
	"net/http"
)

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
	CodeUnknownPart       Code = "MES-PLC-010" // part_id not in the part master data
	CodeUnknownCustomer   Code = "MES-PLC-011" // customer_id not in the customer master data
	CodeUnknownComponent  Code = "MES-PLC-012" // metadata.component_id not in the part master data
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
	CodeConflict               Code = "MES-REQ-005"
	CodeUnauthorized           Code = "MES-REQ-006" // write without the ingest token
	CodeDBUnavailable          Code = "MES-DB-001"
)

// ErrNotFound is wrapped by services when a requested record does not exist.
var ErrNotFound = errors.New("not found")

// Error is a coded failure: a hard fault on one PLC line, or a request-level error.
type Error struct {
	Code    Code
	Field   string
	Message string // client-facing; safe to return in a response body
	Err     error  // internal cause; logged, never returned to clients
}

// New returns a coded error with a client-facing message.
func New(code Code, msg string) *Error { return &Error{Code: code, Message: msg} }

func (e *Error) Error() string {
	msg := "plc: " + string(e.Code)
	if e.Field != "" {
		msg += " field " + e.Field
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }

// Status maps a request-level code to its HTTP status.
func Status(code Code) int {
	switch code {
	case CodeBodyTooLarge:
		return http.StatusRequestEntityTooLarge
	case CodeUnsupportedContentType:
		return http.StatusUnsupportedMediaType
	case CodeNotFound:
		return http.StatusNotFound
	case CodeConflict:
		return http.StatusConflict
	case CodeUnauthorized:
		return http.StatusUnauthorized
	case CodeDBUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusBadRequest
}

// Classify turns any error a handler returns into a code and client message.
// Unknown errors are infrastructure failures and never leak their text.
func Classify(err error) (Code, string) {
	var e *Error
	switch {
	case errors.As(err, &e):
		if e.Message != "" {
			return e.Code, e.Message
		}
		if e.Err != nil && Status(e.Code) < http.StatusInternalServerError {
			return e.Code, e.Err.Error()
		}
		return e.Code, string(e.Code)
	case errors.Is(err, ErrNotFound):
		return CodeNotFound, "not found"
	}
	return CodeDBUnavailable, "database unavailable"
}
