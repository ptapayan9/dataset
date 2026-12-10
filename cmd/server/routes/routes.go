// Package routes is the single route registry: every api package with
// endpoints is listed here. routes_test fails if one is missing.
package routes

import (
	"github.com/ptapayan9/dataset/api/common/benchmark"
	"github.com/ptapayan9/dataset/api/common/health"
	"github.com/ptapayan9/dataset/api/common/tracing"
	"github.com/ptapayan9/dataset/api/design/masterdata"
	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/api/execution/plcevent"
	"github.com/ptapayan9/dataset/api/quality/analytics"
	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/api/quality/fault"
	"github.com/ptapayan9/dataset/lib/route"
)

// Deps holds the built handlers, wired in cmd/server/main.go.
type Deps struct {
	Health     *health.Handler
	PLCEvent   *plcevent.Handler
	Order      *order.Handler
	Cycle      *cycle.Handler
	Fault      *fault.Handler
	Analytics  *analytics.Handler
	Benchmark  *benchmark.Handler
	MasterData *masterdata.Handler
	Tracing    *tracing.Handler
	// scaffold:deps
}

// Entry ties an api package's routes to its import path.
type Entry struct {
	Routes  route.Routes
	Package string
}

// Registered lists every api package's routes.
func Registered(d Deps) []Entry {
	return []Entry{
		{d.Health.Routes(), "github.com/ptapayan9/dataset/api/common/health"},
		{d.PLCEvent.Routes(), "github.com/ptapayan9/dataset/api/execution/plcevent"},
		{d.Order.Routes(), "github.com/ptapayan9/dataset/api/execution/order"},
		{d.Cycle.Routes(), "github.com/ptapayan9/dataset/api/quality/cycle"},
		{d.Fault.Routes(), "github.com/ptapayan9/dataset/api/quality/fault"},
		{d.Analytics.Routes(), "github.com/ptapayan9/dataset/api/quality/analytics"},
		{d.Benchmark.Routes(), "github.com/ptapayan9/dataset/api/common/benchmark"},
		{d.MasterData.Routes(), "github.com/ptapayan9/dataset/api/design/masterdata"},
		{d.Tracing.Routes(), "github.com/ptapayan9/dataset/api/common/tracing"},
		// scaffold:register
	}
}

// All flattens entries for route.Mount.
func All(entries []Entry) []route.Routes {
	out := make([]route.Routes, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Routes)
	}
	return out
}
