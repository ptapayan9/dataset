package analytics

import (
	"net/http"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

// Handler serves the analytics endpoints.
type Handler struct {
	svc Service
}

// NewHandler returns the analytics handler.
func NewHandler(s Service) *Handler { return &Handler{svc: s} }

// Routes lists the analytics endpoints. Service metrics need no database
// (TxNone), so the health panel still works when Postgres is down.
func (h *Handler) Routes() route.Routes {
	return route.Routes{
		{Name: "analytics_shopfloor", Method: http.MethodGet, Pattern: "/v1/analytics/shopfloor", Handler: route.Typed(h.shopFloor), Tx: route.TxRead},
		{Name: "analytics_job", Method: http.MethodGet, Pattern: "/v1/analytics/jobs/{job_id}", Handler: route.Typed(h.job), Tx: route.TxRead},
		{Name: "analytics_service", Method: http.MethodGet, Pattern: "/v1/analytics/service", Handler: route.Typed(h.service), Tx: route.TxNone},
	}
}

// shopFloor godoc
//
//	@Summary	Shop-floor analytics: cycle times, top delay reasons, worst presses and tools, alarms
//	@Tags		quality
//	@Produce	json
//	@Success	200	{object}	model.ShopFloor
//	@Failure	503	{object}	model.ErrorBody
//	@Router		/v1/analytics/shopfloor [get]
func (h *Handler) shopFloor(rc *reqctx.Context) (model.ShopFloor, error) {
	return h.svc.ShopFloor(rc)
}

// job godoc
//
//	@Summary	Analytics for one job: cycle timeline, components, phases, alarms, tools
//	@Tags		quality
//	@Produce	json
//	@Param		job_id	path		string	true	"job (order) id"
//	@Success	200		{object}	model.JobAnalytics
//	@Failure	404		{object}	model.ErrorBody
//	@Failure	503		{object}	model.ErrorBody
//	@Router		/v1/analytics/jobs/{job_id} [get]
func (h *Handler) job(rc *reqctx.Context) (model.JobAnalytics, error) {
	return h.svc.Job(rc, rc.Request.PathValue("job_id"))
}

// service godoc
//
//	@Summary	The MES service's own health: throughput, latency, errors, line outcomes
//	@Tags		quality
//	@Produce	json
//	@Success	200	{object}	model.ServiceMetrics
//	@Router		/v1/analytics/service [get]
func (h *Handler) service(rc *reqctx.Context) (model.ServiceMetrics, error) {
	return h.svc.ServiceMetrics(rc), nil
}
