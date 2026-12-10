// Temporary aliases while code moves to model/ (MES-2); removed with internal/.
package store

import "github.com/ptapayan9/dataset/model"

type (
	Outcome          = model.Outcome
	LineResult       = model.LineResult
	Summary          = model.Summary
	MachineSummary   = model.MachineSummary
	CycleFilter      = model.CycleFilter
	CyclePage        = model.CyclePage
	Cycle            = model.Cycle
	OrderView        = model.OrderView
	OrderEvent       = model.OrderEvent
	ComponentSummary = model.ComponentSummary
	FaultCount       = model.FaultCount
)

const (
	OutcomeAccepted  = model.OutcomeAccepted
	OutcomeDuplicate = model.OutcomeDuplicate
)
