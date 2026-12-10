package order

import (
	"net/http"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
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
		{Name: "order_get", Method: http.MethodGet, Pattern: "/v1/orders/{job_id}", Handler: h.get, Tx: route.TxRead},
	}
}

func (h *Handler) get(rc *reqctx.Context) (any, error) {
	return h.svc.Get(rc, rc.Request.PathValue("job_id"))
}
