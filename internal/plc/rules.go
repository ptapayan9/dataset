package plc

import (
	"time"

	"github.com/ptapayan9/dataset/api/quality/cycle"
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

// EvaluateCycle delegates to cycle.Evaluate (bridge, MES-2).
func EvaluateCycle(start, end *time.Time, w Window) (CycleStatus, int) {
	return cycle.Evaluate(start, end, w)
}
