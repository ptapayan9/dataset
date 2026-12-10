package health

import (
	"net/http"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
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
		{Name: "healthz", Method: http.MethodGet, Pattern: "/healthz", Handler: h.live, Tx: route.TxNone},
		{Name: "readyz", Method: http.MethodGet, Pattern: "/readyz", Handler: h.ready, Tx: route.TxNone},
	}
}

func (h *Handler) live(*reqctx.Context) (any, error) {
	return map[string]string{"status": "ok"}, nil
}

func (h *Handler) ready(rc *reqctx.Context) (any, error) {
	if err := h.svc.Ping(rc); err != nil {
		return nil, &errorhandler.Error{Code: errorhandler.CodeDBUnavailable, Message: "database unreachable", Err: err}
	}
	return map[string]string{"status": "ready"}, nil
}
