package plc

import (
	"time"

	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/api/quality/cycle"
)

// NextState delegates to order.NextState (bridge, MES-2).
func NextState(e Event) (OrderState, bool) { return order.NextState(e) }

// EvaluateCycle delegates to cycle.Evaluate (bridge, MES-2).
func EvaluateCycle(start, end *time.Time, w Window) (CycleStatus, int) {
	return cycle.Evaluate(start, end, w)
}
