package fault

import (
	"sync"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// MockService records codes in memory and returns fixed counts.
type MockService struct {
	mu       sync.Mutex
	Counts   []model.FaultCount
	Recorded []errorhandler.Code
	Err      error
}

func (m *MockService) Record(_ *reqctx.Context, _, _ string, code errorhandler.Code, _ string, _ []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Recorded = append(m.Recorded, code)
	return m.Err
}

func (m *MockService) Summary(*reqctx.Context) ([]model.FaultCount, error) { return m.Counts, m.Err }
