// Package response writes JSON bodies and the standard error body.
package response

import (
	"encoding/json"
	"net/http"

	"github.com/ptapayan9/dataset/lib/errorhandler"
)

// ErrorBody is the body of every error response.
type ErrorBody struct {
	RequestID string            `json:"request_id"`
	Code      errorhandler.Code `json:"code"`
	Message   string            `json:"message"`
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// An encode error here means the client went away; nothing useful to do.
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes the error body with the code's HTTP status.
func WriteError(w http.ResponseWriter, requestID string, code errorhandler.Code, msg string) {
	WriteJSON(w, errorhandler.Status(code), ErrorBody{RequestID: requestID, Code: code, Message: msg})
}
