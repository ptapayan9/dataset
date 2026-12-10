package plc

import "time"

// OrderState is the state of a manufacturing order, owned by the service.
type OrderState string

const (
	StateWIP       OrderState = "WIP"
	StateCompleted OrderState = "COMPLETED"
	StateScrap     OrderState = "SCRAP"
	StateHoldNC    OrderState = "HOLD_NC"
)

// NextState returns the order state an event moves the order to. ok is false
// for informational and cycle/inspection events, which never change order state.
func NextState(e Event) (state OrderState, ok bool) {
	switch e.Type {
	case TypeJobCreated, TypeToolReady, TypeJobStarted, TypeJobUnblocked:
		return StateWIP, true
	case TypeJobBlocked, TypeJobHold:
		return StateHoldNC, true
	case TypeJobCompleted:
		if good, isNum := e.Metadata["good_quantity"].(float64); isNum && good == 0 {
			return StateScrap, true
		}
		return StateCompleted, true
	}
	return "", false
}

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

// EvaluateCycle classifies a cycle from its start and end. deviationSeconds is
// how far outside the window the duration is (0 when passed or incomplete).
func EvaluateCycle(start, end *time.Time, w Window) (status CycleStatus, deviationSeconds int) {
	switch {
	case end == nil:
		return CycleOpen, 0
	case start == nil:
		return CycleMissingStart, 0
	}
	d := end.Sub(*start)
	switch {
	case d < w.Min:
		return CycleFailed, int((w.Min - d).Seconds())
	case d > w.Max:
		return CycleFailed, int((d - w.Max).Seconds())
	}
	return CyclePassed, 0
}
