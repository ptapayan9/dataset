package event

import "github.com/ptapayan9/dataset/model"

// MockService is a fixed registry for tests: every type maps to "et_<name>".
type MockService struct {
	Types []model.EventType
}

func (m *MockService) Registry() model.Registry {
	reg := model.Registry{}
	for _, t := range m.Types {
		reg[t] = struct{}{}
	}
	return reg
}

func (m *MockService) ID(t model.EventType) (string, bool) {
	for _, have := range m.Types {
		if have == t {
			return "et_" + string(t), true
		}
	}
	return "", false
}
