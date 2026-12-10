package benchmark

import (
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// MockService returns fixed results and records the last params.
type MockService struct {
	LiveOut    model.LiveMetrics
	RunOut     model.BenchmarkRun
	History    []model.BenchmarkRun
	LastParams model.BenchmarkParams
	Err        error
}

func (m *MockService) Live(*reqctx.Context) model.LiveMetrics { return m.LiveOut }

func (m *MockService) Run(_ *reqctx.Context, p model.BenchmarkParams) (model.BenchmarkRun, error) {
	m.LastParams = p
	return m.RunOut, m.Err
}

func (m *MockService) Runs(*reqctx.Context) ([]model.BenchmarkRun, error) { return m.History, m.Err }
