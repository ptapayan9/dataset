package plcevent

import (
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// MockService records the last call and returns a fixed result.
type MockService struct {
	Calls      int
	LastBody   []byte
	LastNDJSON bool
	Resp       model.IngestResponse
	Err        error
}

func (m *MockService) Ingest(rc *reqctx.Context, body []byte, ndjson bool) (model.IngestResponse, error) {
	m.Calls++
	m.LastBody, m.LastNDJSON = body, ndjson
	resp := m.Resp
	resp.RequestID = rc.ID
	if resp.Rejected == nil {
		resp.Rejected = []model.RejectedLine{}
	}
	return resp, m.Err
}
