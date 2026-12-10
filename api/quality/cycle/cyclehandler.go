package cycle

import (
	"net/http"
	"strconv"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

var validStatuses = map[string]bool{
	"": true, string(model.CycleOpen): true, string(model.CycleMissingStart): true,
	string(model.CyclePassed): true, string(model.CycleFailed): true,
}

// Handler serves the cycle endpoints.
type Handler struct {
	svc Service
}

// NewHandler returns the cycle handler.
func NewHandler(s Service) *Handler { return &Handler{svc: s} }

// Routes lists the cycle endpoints.
func (h *Handler) Routes() route.Routes {
	return route.Routes{
		{Name: "cycle_summary", Method: http.MethodGet, Pattern: "/v1/cycles/summary", Handler: h.summary, Tx: route.TxRead},
		{Name: "cycle_list", Method: http.MethodGet, Pattern: "/v1/cycles", Handler: h.list, Tx: route.TxRead},
	}
}

func (h *Handler) summary(rc *reqctx.Context) (any, error) {
	return h.svc.Summary(rc)
}

func (h *Handler) list(rc *reqctx.Context) (any, error) {
	q := rc.Request.URL.Query()
	f := model.CycleFilter{
		Status: q.Get("status"), MachineID: q.Get("machine_id"), JobID: q.Get("job_id"),
		ComponentID: q.Get("component_id"), Cursor: q.Get("cursor"),
	}
	if !validStatuses[f.Status] {
		return nil, errorhandler.New(errorhandler.CodeInvalidQuery, "status must be open, missing_start, passed or failed")
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxLimit {
			return nil, errorhandler.New(errorhandler.CodeInvalidQuery, "limit must be 1-500")
		}
		f.Limit = n
	}
	return h.svc.List(rc, f)
}
