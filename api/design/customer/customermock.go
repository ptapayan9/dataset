package customer

import "github.com/ptapayan9/dataset/lib/reqctx"

// MockService returns "<prefix><sourceID>" ids without a database.
type MockService struct {
	Err error
}

func (m MockService) FindOrCreate(_ *reqctx.Context, sourceID, _ string) (*string, error) {
	if m.Err != nil || sourceID == "" {
		return nil, m.Err
	}
	id := "customer_" + sourceID
	return &id, nil
}

// Lookup finds every non-empty id.
func (m MockService) Lookup(_ *reqctx.Context, sourceID string) (string, bool, error) {
	if m.Err != nil || sourceID == "" {
		return "", false, m.Err
	}
	return "customer_" + sourceID, true, nil
}
