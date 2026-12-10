package cycle

import (
	"sync"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// MockService records calls and returns fixed results.
type MockService struct {
	mu         sync.Mutex
	LastFilter model.CycleFilter
	Recorded   []model.Event
	Faults     []model.Fault
	Err        error
}

func (m *MockService) Record(_ *reqctx.Context, _ string, _ *string, e model.Event, _ string) ([]model.Fault, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Recorded = append(m.Recorded, e)
	return m.Faults, m.Err
}

func (m *MockService) Summary(*reqctx.Context) (model.Summary, error) {
	return model.Summary{Machines: []model.MachineSummary{}}, m.Err
}

func (m *MockService) List(_ *reqctx.Context, f model.CycleFilter) (model.CyclePage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.LastFilter = f
	return model.CyclePage{Cycles: []model.Cycle{}}, m.Err
}
