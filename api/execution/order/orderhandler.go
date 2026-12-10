package order

import (
	"net/http"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

// Handler serves the order endpoints.
type Handler struct {
	svc Service
}

// NewHandler returns the order handler.
func NewHandler(s Service) *Handler { return &Handler{svc: s} }

// Routes lists the order endpoints.
func (h *Handler) Routes() route.Routes {
	return route.Routes{
		{Name: "order_get", Method: http.MethodGet, Pattern: "/v1/orders/{job_id}", Handler: route.Typed(h.get), Tx: route.TxRead},
	}
}

// get godoc
//
//	@Summary	Order state, event history and per-component cycle results
//	@Tags		execution
//	@Produce	json
//	@Param		job_id	path		string	true	"job (order) id"
//	@Success	200		{object}	model.OrderView
//	@Failure	404		{object}	model.ErrorBody
//	@Failure	503		{object}	model.ErrorBody
//	@Router		/v1/orders/{job_id} [get]
func (h *Handler) get(rc *reqctx.Context) (model.OrderView, error) {
	return h.svc.Get(rc, rc.Request.PathValue("job_id"))
}
