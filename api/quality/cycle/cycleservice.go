// Package cycle pairs cycle_start with cycle_completed per component and
// judges each cycle against the expected window (5–15 min by default).
// A cycle outside the window is a finding, never an error.
package cycle

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// Cycle list paging limits.
const (
	DefaultLimit = 50
	MaxLimit     = 500
)

// cycleTimeTolerance is how far the timestamp-derived duration may differ from
// the PLC's reported cycle_time_seconds before it is flagged.
const cycleTimeTolerance = 1.0 // seconds

// Service records cycle halves and answers cycle queries.
type Service interface {
	// Record stores one half of a component cycle (start or completion) on
	// rc.Tx() and re-evaluates it once both halves exist. Either half may
	// arrive first. The component must exist in the part master data
	// (*errorhandler.Error CodeUnknownComponent otherwise). Returns soft
	// faults (cycle_time_mismatch).
	Record(rc *reqctx.Context, orderID string, parentPartID *string, e model.Event, createdBy string) ([]model.Fault, error)
	Summary(rc *reqctx.Context) (model.Summary, error)
	List(rc *reqctx.Context, f model.CycleFilter) (model.CyclePage, error)
}

type service struct {
	parts  part.Service
	window model.Window
}

// NewService returns the cycle service.
func NewService(parts part.Service, w model.Window) Service {
	return &service{parts: parts, window: w}
}

// Evaluate classifies a cycle from its start and end. deviationSeconds is how
// far outside the window the duration is (0 when passed or incomplete).
func Evaluate(start, end *time.Time, w model.Window) (status model.CycleStatus, deviationSeconds int) {
	switch {
	case end == nil:
		return model.CycleOpen, 0
	case start == nil:
		return model.CycleMissingStart, 0
	}
	d := end.Sub(*start)
	switch {
	case d < w.Min:
		return model.CycleFailed, int((w.Min - d).Seconds())
	case d > w.Max:
		return model.CycleFailed, int((d - w.Max).Seconds())
	}
	return model.CyclePassed, 0
}

func (s *service) Record(rc *reqctx.Context, orderID string, parentPartID *string, e model.Event, createdBy string) ([]model.Fault, error) {
	cid, found, err := s.parts.Lookup(rc, e.ComponentID)
	if err != nil {
		return nil, fmt.Errorf("cycle %s: component: %w", e.CycleID, err)
	}
	if !found {
		return nil, &errorhandler.Error{Code: errorhandler.CodeUnknownComponent, Field: "metadata.component_id",
			Message: fmt.Sprintf("component %q is not in the part master data", e.ComponentID)}
	}
	componentID := &cid
	half := cycleHalf{cycleID: e.CycleID, orderID: orderID, componentID: componentID, machineID: e.MachineID, createdBy: createdBy}
	if e.Type == model.TypeCycleStart {
		half.startedAt = &e.Timestamp
	} else {
		half.completedAt = &e.Timestamp
		half.quantity = &e.Quantity
		half.cycleTime = e.CycleTimeSeconds
		if f, ok := e.Metadata["failure"]; ok && f != nil {
			if half.failure, err = json.Marshal(f); err != nil {
				return nil, fmt.Errorf("cycle %s: failure breakdown: %w", e.CycleID, err)
			}
		}
	}

	row, err := dbUpsertHalf(rc, half)
	if err != nil {
		return nil, fmt.Errorf("cycle %s: upsert: %w", e.CycleID, err)
	}
	status, deviation := Evaluate(row.start, row.end, s.window)
	var duration *int
	var faults []model.Fault
	if row.start != nil && row.end != nil {
		d := int(row.end.Sub(*row.start).Seconds())
		duration = &d
		if row.reportedSeconds != nil && math.Abs(float64(d)-*row.reportedSeconds) > cycleTimeTolerance {
			faults = append(faults, model.Fault{Code: errorhandler.CodeCycleTimeMismatch,
				Detail: fmt.Sprintf("cycle %s: timestamps give %ds, PLC reported %.0fs", e.CycleID, d, *row.reportedSeconds)})
		}
	}
	if err := dbSetEvaluation(rc, row.id, status, deviation, duration); err != nil {
		return nil, fmt.Errorf("cycle %s: evaluate: %w", e.CycleID, err)
	}
	return faults, nil
}

func (s *service) Summary(rc *reqctx.Context) (model.Summary, error) {
	machines, err := dbMachineSummaries(rc)
	if err != nil {
		return model.Summary{}, fmt.Errorf("cycle summary: %w", err)
	}
	sum := model.Summary{Machines: machines}
	for _, m := range machines {
		sum.Passed += m.Passed
		sum.Failed += m.Failed
		sum.Open += m.Open
		sum.MissingStart += m.MissingStart
	}
	sum.Total = sum.Passed + sum.Failed + sum.Open + sum.MissingStart
	if done := sum.Passed + sum.Failed; done > 0 {
		sum.PassRate = float64(sum.Passed) / float64(done)
	}
	return sum, nil
}

func (s *service) List(rc *reqctx.Context, f model.CycleFilter) (model.CyclePage, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	cycles, ids, err := dbList(rc, f, limit+1)
	if err != nil {
		return model.CyclePage{}, fmt.Errorf("list cycles: %w", err)
	}
	page := model.CyclePage{Cycles: cycles}
	if len(cycles) > limit {
		page.Cycles = cycles[:limit]
		page.NextCursor = ids[limit-1]
	}
	if page.Cycles == nil {
		page.Cycles = []model.Cycle{}
	}
	return page, nil
}
