package part

import "github.com/ptapayan9/dataset/lib/reqctx"

// MockService returns "part_<sourceID>" ids without a database.
type MockService struct {
	Err error
}

func (m MockService) FindOrCreate(_ *reqctx.Context, sourceID, _ string, _ *string, _ string) (*string, error) {
	if m.Err != nil || sourceID == "" {
		return nil, m.Err
	}
	id := "part_" + sourceID
	return &id, nil
}

// Lookup finds every non-empty id.
func (m MockService) Lookup(_ *reqctx.Context, sourceID string) (string, bool, error) {
	if m.Err != nil || sourceID == "" {
		return "", false, m.Err
	}
	return "part_" + sourceID, true, nil
}
