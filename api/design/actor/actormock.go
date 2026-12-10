package actor

import "github.com/ptapayan9/dataset/lib/reqctx"

// MockService returns "<prefix><sourceID>" ids without a database.
type MockService struct {
	Err error
}

func (m MockService) FindOrCreate(_ *reqctx.Context, sourceID, _ string) (*string, error) {
	if m.Err != nil || sourceID == "" {
		return nil, m.Err
	}
	id := "actor_" + sourceID
	return &id, nil
}
