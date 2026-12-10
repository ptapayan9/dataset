package plcevent

import (
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
)

const (
	contentTypeJSON   = "application/json"
	contentTypeNDJSON = "application/x-ndjson"
)

// Handler serves the PLC ingest endpoint.
type Handler struct {
	svc     Service
	maxBody int64
}

// NewHandler returns the ingest handler; bodies over maxBody are refused.
func NewHandler(s Service, maxBody int64) *Handler { return &Handler{svc: s, maxBody: maxBody} }

// Routes lists the ingest endpoint. TxNone: the service opens one transaction per line.
func (h *Handler) Routes() route.Routes {
	return route.Routes{
		{Name: "plc_events_ingest", Method: http.MethodPost, Pattern: "/v1/plc/events", Handler: h.ingest, Tx: route.TxNone},
	}
}

func (h *Handler) ingest(rc *reqctx.Context) (any, error) {
	mediaType, _, err := mime.ParseMediaType(rc.Request.Header.Get("Content-Type"))
	if err != nil || (mediaType != contentTypeJSON && mediaType != contentTypeNDJSON) {
		return nil, errorhandler.New(errorhandler.CodeUnsupportedContentType, "use application/json or application/x-ndjson")
	}
	// Read the whole (bounded) body before touching the database, so an
	// oversized request writes nothing.
	body, err := io.ReadAll(http.MaxBytesReader(nil, rc.Request.Body, h.maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, errorhandler.New(errorhandler.CodeBodyTooLarge, "request body too large")
		}
		return nil, errorhandler.New(errorhandler.CodeMalformedJSON, "could not read body")
	}
	return h.svc.Ingest(rc, body, mediaType == contentTypeNDJSON)
}
