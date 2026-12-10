package masterdata

import (
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// MockService records what it was asked to load.
type MockService struct {
	Loaded model.MasterData
	Err    error
}

func (m *MockService) Load(_ *reqctx.Context, md model.MasterData) (model.MasterLoadResult, error) {
	if err := validate(md); err != nil {
		return model.MasterLoadResult{}, err
	}
	m.Loaded = md
	return model.MasterLoadResult{Customers: len(md.Customers), Parts: len(md.Parts)}, m.Err
}
