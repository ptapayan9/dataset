package route_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/route"
)

func TestRequireToken(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := route.RequireToken("s3cret", next)
	for _, tc := range []struct {
		name, method, auth string
		want               int
	}{
		{"read needs no token", http.MethodGet, "", http.StatusNoContent},
		{"head needs no token", http.MethodHead, "", http.StatusNoContent},
		{"write without token", http.MethodPost, "", http.StatusUnauthorized},
		{"write with wrong token", http.MethodPost, "Bearer nope", http.StatusUnauthorized},
		{"write with bare token", http.MethodPost, "s3cret", http.StatusUnauthorized},
		{"write with token", http.MethodPost, "Bearer s3cret", http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/v1/plc/events", nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if tc.want == http.StatusUnauthorized {
				var body struct {
					RequestID string `json:"request_id"`
					Code      errorhandler.Code
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Code != errorhandler.CodeUnauthorized ||
					body.RequestID == "" || rec.Header().Get("X-Request-ID") != body.RequestID {
					t.Fatalf("body = %s", rec.Body.String())
				}
				if rec.Header().Get("WWW-Authenticate") != "Bearer" {
					t.Fatalf("missing WWW-Authenticate")
				}
			}
		})
	}
}

func TestRequireTokenEmptyIsOpen(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	rec := httptest.NewRecorder()
	route.RequireToken("", next).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/plc/events", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d: no token configured must leave writes open (local dev)", rec.Code)
	}
}
