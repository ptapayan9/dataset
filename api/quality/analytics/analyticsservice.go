// Package analytics answers "why is this slow?": shop-floor and per-job numbers
// computed from cycles and the phases PLCs report, plus the service's own health.
package analytics

import (
	"fmt"
	"time"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// List lengths for the "top N" sections.
const (
	topReasons = 5
	topPresses = 5
	topTools   = 5
	topAlarms  = 6
	maxPoints  = 500
)

var errOrderNotFound = &errorhandler.Error{Code: errorhandler.CodeNotFound, Message: "order not found", Err: errorhandler.ErrNotFound}

// Snapshotter supplies the service's own metrics (lib/metrics implements it).
type Snapshotter interface {
	Snapshot(now time.Time) model.ServiceMetrics
}

// Service computes analytics.
type Service interface {
	ShopFloor(rc *reqctx.Context) (model.ShopFloor, error)
	Job(rc *reqctx.Context, jobID string) (model.JobAnalytics, error)
	ServiceMetrics(rc *reqctx.Context) model.ServiceMetrics
}

type service struct {
	metrics Snapshotter
}

// NewService returns the analytics service; metrics may be nil (zero snapshot).
func NewService(metrics Snapshotter) Service { return &service{metrics: metrics} }

func (s *service) ShopFloor(rc *reqctx.Context) (model.ShopFloor, error) {
	var sf model.ShopFloor
	var err error
	var passed, failed int
	if sf.Cycles, passed, failed, sf.CycleTimeS, err = dbCycleStats(rc, ""); err != nil {
		return model.ShopFloor{}, fmt.Errorf("shop floor: stats: %w", err)
	}
	sf.PassRate = passRate(passed, failed)
	if sf.TopReasons, err = dbTopReasons(rc, topReasons); err != nil {
		return model.ShopFloor{}, fmt.Errorf("shop floor: reasons: %w", err)
	}
	if sf.WorstPress, err = dbWorstPresses(rc, topPresses); err != nil {
		return model.ShopFloor{}, fmt.Errorf("shop floor: presses: %w", err)
	}
	if sf.ToolChanges, err = dbToolChanges(rc, "", topTools); err != nil {
		return model.ShopFloor{}, fmt.Errorf("shop floor: tools: %w", err)
	}
	if sf.TopAlarms, err = dbTopAlarms(rc, "", topAlarms); err != nil {
		return model.ShopFloor{}, fmt.Errorf("shop floor: alarms: %w", err)
	}
	if sf.PhaseTotals, err = dbPhaseTotals(rc, ""); err != nil {
		return model.ShopFloor{}, fmt.Errorf("shop floor: phases: %w", err)
	}
	return sf, nil
}

func (s *service) Job(rc *reqctx.Context, jobID string) (model.JobAnalytics, error) {
	j, orderID, found, err := dbJobHeader(rc, jobID)
	if err != nil {
		return model.JobAnalytics{}, fmt.Errorf("job %s: %w", jobID, err)
	}
	if !found {
		return model.JobAnalytics{}, fmt.Errorf("job %s: %w", jobID, errOrderNotFound)
	}
	if j.Cycles, j.Passed, j.Failed, j.CycleTimeS, err = dbCycleStats(rc, orderID); err != nil {
		return model.JobAnalytics{}, fmt.Errorf("job %s: stats: %w", jobID, err)
	}
	j.PassRate = passRate(j.Passed, j.Failed)
	steps := []struct {
		name string
		run  func() error
	}{
		{"timeline", func() (e error) { j.Timeline, e = dbTimeline(rc, orderID, maxPoints); return }},
		{"components", func() (e error) { j.Components, e = dbComponents(rc, orderID); return }},
		{"phases", func() (e error) { j.PhaseTotals, e = dbPhaseTotals(rc, orderID); return }},
		{"alarms", func() (e error) { j.TopAlarms, e = dbTopAlarms(rc, orderID, topAlarms); return }},
		{"tools", func() (e error) { j.ToolChanges, e = dbToolChanges(rc, orderID, topTools); return }},
		{"machines", func() (e error) { j.Machines, e = dbMachines(rc, orderID); return }},
	}
	for _, st := range steps {
		if err := st.run(); err != nil {
			return model.JobAnalytics{}, fmt.Errorf("job %s: %s: %w", jobID, st.name, err)
		}
	}
	return j, nil
}

func (s *service) ServiceMetrics(*reqctx.Context) model.ServiceMetrics {
	if s.metrics == nil {
		return model.ServiceMetrics{}
	}
	return s.metrics.Snapshot(time.Now())
}

func passRate(passed, failed int) float64 {
	if passed+failed == 0 {
		return 0
	}
	return float64(passed) / float64(passed+failed)
}
