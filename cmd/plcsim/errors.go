package main

import (
	"errors"
	"fmt"
)

// Usage errors: main exits with exitUsage for these.
var (
	errUnknownCommand   = errors.New("plcsim: unknown command")
	errUnknownEventType = errors.New("plcsim: unknown event type")
	errMissingFlag      = errors.New("plcsim: missing required flag")
	errInvalidFlag      = errors.New("plcsim: invalid flag value")
)

// errReplayFailures reports that at least one replay batch was not accepted.
var errReplayFailures = errors.New("plcsim: replay had failed batches")

// statusError is a non-2xx response from the ingest service.
type statusError struct {
	Status int
	Body   string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("plcsim: service returned %d: %s", e.Status, e.Body)
}
