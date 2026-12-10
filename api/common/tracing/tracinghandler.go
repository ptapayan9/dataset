package tracing

import (
	"net/http"
	"strconv"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

var validStatuses = map[string]bool{"": true, "accepted": true, "duplicate": true, "rejected": true, "error": true}

// Handler serves the tracing endpoints.
type Handler struct {
	svc Service
}

// NewHandler returns the tracing handler.
func NewHandler(s Service) *Handler { return &Handler{svc: s} }

// Routes lists the tracing endpoints.
func (h *Handler) Routes() route.Routes {
	return route.Routes{
		{Name: "trace_list", Method: http.MethodGet, Pattern: "/v1/traces", Handler: route.Typed(h.list), Tx: route.TxRead},
		{Name: "trace_summary", Method: http.MethodGet, Pattern: "/v1/traces/summary", Handler: route.Typed(h.summary), Tx: route.TxRead},
		{Name: "trace_get", Method: http.MethodGet, Pattern: "/v1/traces/{id}", Handler: route.Typed(h.get), Tx: route.TxRead},
	}
}

// list godoc
//
//	@Summary	Search traces, newest first
//	@Tags		common
//	@Produce	json
//	@Param		status		query		string	false	"accepted, duplicate, rejected or error"
//	@Param		code		query		string	false	"error code, e.g. MES-PLC-010"
//	@Param		job_id		query		string	false	"job"
//	@Param		cycle_id	query		string	false	"cycle"
//	@Param		part_id		query		string	false	"part"
//	@Param		machine_id	query		string	false	"press"
//	@Param		xid			query		string	false	"PLC event id"
//	@Param		request_id	query		string	false	"HTTP request id"
//	@Param		run_id		query		string	false	"replay run id (X-Run-ID)"
//	@Param		q			query		string	false	"free text: xid prefix, or exact job/part/cycle/press/request/run/code"
//	@Param		limit		query		int		false	"1-500 (default 100)"
//	@Param		cursor		query		string	false	"next_cursor from the previous page"
//	@Success	200			{object}	model.TracePage
//	@Failure	400			{object}	model.ErrorBody
//	@Router		/v1/traces [get]
func (h *Handler) list(rc *reqctx.Context) (model.TracePage, error) {
	q := rc.Request.URL.Query()
	f := model.TraceFilter{
		Status: q.Get("status"), Code: q.Get("code"), JobID: q.Get("job_id"), CycleID: q.Get("cycle_id"),
		PartID: q.Get("part_id"), MachineID: q.Get("machine_id"), XID: q.Get("xid"), RequestID: q.Get("request_id"),
		RunID: q.Get("run_id"), Query: q.Get("q"), Cursor: q.Get("cursor"),
	}
	if !validStatuses[f.Status] {
		return model.TracePage{}, errorhandler.New(errorhandler.CodeInvalidQuery, "status must be accepted, duplicate, rejected or error")
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxLimit {
			return model.TracePage{}, errorhandler.New(errorhandler.CodeInvalidQuery, "limit must be 1-500")
		}
		f.Limit = n
	}
	return h.svc.List(rc, f)
}

// summary godoc
//
//	@Summary	Trace counts by status, code and run, plus a per-minute timeline
//	@Tags		common
//	@Produce	json
//	@Param		minutes	query		int	false	"window in minutes, 1-1440 (default 60)"
//	@Success	200		{object}	model.TraceSummary
//	@Failure	400		{object}	model.ErrorBody
//	@Router		/v1/traces/summary [get]
func (h *Handler) summary(rc *reqctx.Context) (model.TraceSummary, error) {
	window := DefaultWindowMins
	if v := rc.Request.URL.Query().Get("minutes"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxWindowMins {
			return model.TraceSummary{}, errorhandler.New(errorhandler.CodeInvalidQuery, "minutes must be 1-1440")
		}
		window = n
	}
	return h.svc.Summary(rc, window)
}

// get godoc
//
//	@Summary	One trace with its spans, soft faults and raw payload
//	@Tags		common
//	@Produce	json
//	@Param		id	path		string	true	"trace id"
//	@Success	200	{object}	model.Trace
//	@Failure	404	{object}	model.ErrorBody
//	@Router		/v1/traces/{id} [get]
func (h *Handler) get(rc *reqctx.Context) (model.Trace, error) {
	return h.svc.Get(rc, rc.Request.PathValue("id"))
}
