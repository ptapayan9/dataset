package api

import (
	"net/http"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/response"
)

// Temporary shims onto lib/response (MES-2); removed with internal/.
func writeError(w http.ResponseWriter, r *http.Request, code errorhandler.Code, msg string) {
	response.WriteError(w, requestID(r.Context()), code, msg)
}

func writeJSON(w http.ResponseWriter, status int, v any) { response.WriteJSON(w, status, v) }
