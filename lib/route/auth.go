package route

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/response"
)

const bearerPrefix = "Bearer "

// RequireToken guards every write (any method but GET and HEAD) with a shared
// bearer token, so a service reachable from the internet only accepts PLC data
// and master-data loads from callers holding the token. Reads stay open for the
// page. An empty token disables the check (local dev).
func RequireToken(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	want := []byte(token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), bearerPrefix)
		if !ok || subtle.ConstantTimeCompare([]byte(got), want) != 1 {
			id := xid.New().String()
			w.Header().Set(requestIDHeader, id)
			w.Header().Set("WWW-Authenticate", "Bearer")
			response.WriteError(w, id, errorhandler.CodeUnauthorized, "missing or invalid ingest token")
			return
		}
		next.ServeHTTP(w, r)
	})
}
