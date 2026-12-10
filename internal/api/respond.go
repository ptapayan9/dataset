package api

import (
	"encoding/json"
	"net/http"

	"github.com/ptapayan9/dataset/internal/plc"
)

// statusFor maps request-level error codes to HTTP status, in one place.
func statusFor(code plc.Code) int {
	switch code {
	case plc.CodeBodyTooLarge:
		return http.StatusRequestEntityTooLarge
	case plc.CodeUnsupportedContentType:
		return http.StatusUnsupportedMediaType
	case plc.CodeNotFound:
		return http.StatusNotFound
	case plc.CodeDBUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusBadRequest
}

type errorBody struct {
	RequestID string   `json:"request_id"`
	Code      plc.Code `json:"code"`
	Message   string   `json:"message"`
}

func writeError(w http.ResponseWriter, r *http.Request, code plc.Code, msg string) {
	writeJSON(w, statusFor(code), errorBody{RequestID: requestID(r.Context()), Code: code, Message: msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// An encode error here means the client went away; nothing useful to do.
	_ = json.NewEncoder(w).Encode(v)
}
