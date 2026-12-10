package fault

import (
	"net/http"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
)

// Handler serves the fault endpoints.
type Handler struct {
	svc Service
}

// NewHandler returns the fault handler.
func NewHandler(s Service) *Handler { return &Handler{svc: s} }

// Routes lists the fault endpoints.
func (h *Handler) Routes() route.Routes {
	return route.Routes{
		{Name: "fault_summary", Method: http.MethodGet, Pattern: "/v1/faults/summary", Handler: h.summary, Tx: route.TxRead},
	}
}

func (h *Handler) summary(rc *reqctx.Context) (any, error) {
	return h.svc.Summary(rc)
}
