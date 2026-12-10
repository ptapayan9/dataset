package order

import (
	"fmt"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// MockService serves fixed orders and accepts every event.
type MockService struct {
	Orders map[string]model.OrderView
	Err    error
}

func (m *MockService) Lock(_ *reqctx.Context, jobID string, customerID, partID *string, _ string) (model.LockedOrder, error) {
	return model.LockedOrder{ID: "ord_" + jobID, CustomerID: customerID, PartID: partID}, m.Err
}

func (m *MockService) RecordEvent(*reqctx.Context, model.LockedOrder, string, *string, model.Event, string) (bool, string, error) {
	return m.Err == nil, "", m.Err
}

func (m *MockService) Apply(*reqctx.Context, model.LockedOrder, model.Event, string, *string, *string) ([]model.Fault, error) {
	return nil, m.Err
}

func (m *MockService) Get(_ *reqctx.Context, jobID string) (model.OrderView, error) {
	o, ok := m.Orders[jobID]
	if !ok {
		return model.OrderView{}, fmt.Errorf("get order %s: %w", jobID, errorhandler.ErrNotFound)
	}
	return o, m.Err
}
