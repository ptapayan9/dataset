package analytics

import (
	"fmt"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// MockService returns fixed analytics; unknown jobs are not found.
type MockService struct {
	Floor   model.ShopFloor
	Jobs    map[string]model.JobAnalytics
	Metrics model.ServiceMetrics
	Err     error
}

func (m *MockService) ShopFloor(*reqctx.Context) (model.ShopFloor, error) { return m.Floor, m.Err }

func (m *MockService) Job(_ *reqctx.Context, jobID string) (model.JobAnalytics, error) {
	j, ok := m.Jobs[jobID]
	if !ok {
		return model.JobAnalytics{}, fmt.Errorf("job %s: %w", jobID, errOrderNotFound)
	}
	return j, m.Err
}

func (m *MockService) ServiceMetrics(*reqctx.Context) model.ServiceMetrics { return m.Metrics }
