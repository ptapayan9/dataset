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
		{Name: "cycle_summary", Method: http.MethodGet, Pattern: "/v1/cycles/summary", Handler: route.Typed(h.summary), Tx: route.TxRead},
		{Name: "cycle_list", Method: http.MethodGet, Pattern: "/v1/cycles", Handler: route.Typed(h.list), Tx: route.TxRead},
	}
}

// summary godoc
//
//	@Summary	Cycle pass/fail totals and per-machine results
//	@Tags		quality
//	@Produce	json
//	@Success	200	{object}	model.Summary
//	@Failure	503	{object}	model.ErrorBody
//	@Router		/v1/cycles/summary [get]
func (h *Handler) summary(rc *reqctx.Context) (model.Summary, error) {
	return h.svc.Summary(rc)
}

// list godoc
//
//	@Summary	List cycles
//	@Tags		quality
//	@Produce	json
//	@Param		status			query		string	false	"open, missing_start, passed or failed"
//	@Param		machine_id		query		string	false	"machine id"
//	@Param		job_id			query		string	false	"job (order) id"
//	@Param		component_id	query		string	false	"component part id"
//	@Param		limit			query		int		false	"page size, 1-500 (default 50)"
//	@Param		cursor			query		string	false	"next_cursor from the previous page"
//	@Success	200				{object}	model.CyclePage
//	@Failure	400				{object}	model.ErrorBody
//	@Failure	503				{object}	model.ErrorBody
//	@Router		/v1/cycles [get]
func (h *Handler) list(rc *reqctx.Context) (model.CyclePage, error) {
	q := rc.Request.URL.Query()
	f := model.CycleFilter{
		Status: q.Get("status"), MachineID: q.Get("machine_id"), JobID: q.Get("job_id"),
		ComponentID: q.Get("component_id"), Cursor: q.Get("cursor"),
	}
	if !validStatuses[f.Status] {
		return model.CyclePage{}, errorhandler.New(errorhandler.CodeInvalidQuery, "status must be open, missing_start, passed or failed")
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxLimit {
			return model.CyclePage{}, errorhandler.New(errorhandler.CodeInvalidQuery, "limit must be 1-500")
		}
		f.Limit = n
	}
	return h.svc.List(rc, f)
}
