package tracing

import (
	"context"
	"fmt"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// MockService serves fixed traces and records list filters.
type MockService struct {
	Traces     map[string]model.Trace
	LastFilter model.TraceFilter
	LastWindow int
	Err        error
}

func (m *MockService) Write(context.Context, []model.Trace) error { return m.Err }

func (m *MockService) List(_ *reqctx.Context, f model.TraceFilter) (model.TracePage, error) {
	m.LastFilter = f
	return model.TracePage{Traces: []model.Trace{}}, m.Err
}

func (m *MockService) Get(_ *reqctx.Context, id string) (model.Trace, error) {
	t, ok := m.Traces[id]
	if !ok {
		return model.Trace{}, fmt.Errorf("tracing: get %s: %w", id, errTraceNotFound)
	}
	return t, m.Err
}

func (m *MockService) Summary(_ *reqctx.Context, w int) (model.TraceSummary, error) {
	m.LastWindow = w
	return model.TraceSummary{}, m.Err
}

func (m *MockService) Prune(context.Context, int) (int64, error) { return 0, m.Err }
