package health

import "github.com/ptapayan9/dataset/lib/reqctx"

// MockService returns Err from Ping.
type MockService struct {
	Err error
}

func (m *MockService) Ping(*reqctx.Context) error { return m.Err }
