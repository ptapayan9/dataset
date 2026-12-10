package fault

import (
	"net/http"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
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
		{Name: "fault_summary", Method: http.MethodGet, Pattern: "/v1/faults/summary", Handler: route.Typed(h.summary), Tx: route.TxRead},
	}
}

// summary godoc
//
//	@Summary	Ingest fault counts by code
//	@Tags		quality
//	@Produce	json
//	@Success	200	{array}		model.FaultCount
//	@Failure	503	{object}	model.ErrorBody
//	@Router		/v1/faults/summary [get]
func (h *Handler) summary(rc *reqctx.Context) ([]model.FaultCount, error) {
	return h.svc.Summary(rc)
}
