package health

import (
	"net/http"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

// Handler serves /healthz and /readyz.
type Handler struct {
	svc Service
}

// NewHandler returns the health handler.
func NewHandler(s Service) *Handler { return &Handler{svc: s} }

// Routes lists the health endpoints.
func (h *Handler) Routes() route.Routes {
	return route.Routes{
		{Name: "healthz", Method: http.MethodGet, Pattern: "/healthz", Handler: route.Typed(h.live), Tx: route.TxNone},
		{Name: "readyz", Method: http.MethodGet, Pattern: "/readyz", Handler: route.Typed(h.ready), Tx: route.TxNone},
	}
}

// live godoc
//
//	@Summary	Liveness
//	@Tags		common
//	@Produce	json
//	@Success	200	{object}	model.Status
//	@Router		/healthz [get]
func (h *Handler) live(*reqctx.Context) (model.Status, error) {
	return model.Status{Status: "ok"}, nil
}

// ready godoc
//
//	@Summary	Readiness (database reachable)
//	@Tags		common
//	@Produce	json
//	@Success	200	{object}	model.Status
//	@Failure	503	{object}	model.ErrorBody
//	@Router		/readyz [get]
func (h *Handler) ready(rc *reqctx.Context) (model.Status, error) {
	if err := h.svc.Ping(rc); err != nil {
		return model.Status{}, &errorhandler.Error{Code: errorhandler.CodeDBUnavailable, Message: "database unreachable", Err: err}
	}
	return model.Status{Status: "ready"}, nil
}
