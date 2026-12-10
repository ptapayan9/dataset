package masterdata

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

const maxMasterBytes = 16 << 20

// Handler serves the master-data endpoint.
type Handler struct {
	svc Service
}

// NewHandler returns the master-data handler.
func NewHandler(s Service) *Handler { return &Handler{svc: s} }

// Routes lists the master-data endpoint (it opens its own transaction).
func (h *Handler) Routes() route.Routes {
	return route.Routes{
		{Name: "master_load", Method: http.MethodPost, Pattern: "/v1/master", Handler: route.Typed(h.load), Tx: route.TxNone},
	}
}

// load godoc
//
//	@Summary		Load master data (customers, parts and their components)
//	@Description	Idempotent upsert, e.g. from an ERP/PLM export. PLC events that refer to a customer, part or component not loaded here are rejected (MES-PLC-010/011/012).
//	@Tags			design
//	@Accept			json
//	@Produce		json
//	@Param			master	body		model.MasterData	true	"customers and parts"
//	@Success		200		{object}	model.MasterLoadResult
//	@Failure		400		{object}	model.ErrorBody
//	@Failure		503		{object}	model.ErrorBody
//	@Router			/v1/master [post]
func (h *Handler) load(rc *reqctx.Context) (model.MasterLoadResult, error) {
	body, err := io.ReadAll(http.MaxBytesReader(nil, rc.Request.Body, maxMasterBytes))
	if err != nil {
		return model.MasterLoadResult{}, errorhandler.New(errorhandler.CodeBodyTooLarge, "master data too large")
	}
	var md model.MasterData
	if err := json.Unmarshal(body, &md); err != nil {
		return model.MasterLoadResult{}, errorhandler.New(errorhandler.CodeInvalidQuery, "master data must be JSON: {customers: [...], parts: [...]}")
	}
	return h.svc.Load(rc, md)
}
