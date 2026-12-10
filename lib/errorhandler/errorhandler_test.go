package errorhandler

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestStatus(t *testing.T) {
	tests := []struct {
		code Code
		want int
	}{
		{CodeBodyTooLarge, http.StatusRequestEntityTooLarge},
		{CodeUnsupportedContentType, http.StatusUnsupportedMediaType},
		{CodeInvalidQuery, http.StatusBadRequest},
		{CodeNotFound, http.StatusNotFound},
		{CodeDBUnavailable, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		if got := Status(tt.code); got != tt.want {
			t.Errorf("Status(%s) = %d, want %d", tt.code, got, tt.want)
		}
	}
}

func TestClassify(t *testing.T) {
	tests := []struct {
		err  error
		want Code
	}{
		{New(CodeInvalidQuery, "limit must be 1-500"), CodeInvalidQuery},
		{fmt.Errorf("get order: %w", ErrNotFound), CodeNotFound},
		{errors.New("connection refused"), CodeDBUnavailable},
	}
	for _, tt := range tests {
		if got, msg := Classify(tt.err); got != tt.want || msg == "" {
			t.Errorf("Classify(%v) = %s %q, want %s", tt.err, got, msg, tt.want)
		}
	}
	if _, msg := Classify(New(CodeInvalidQuery, "limit must be 1-500")); msg != "limit must be 1-500" {
		t.Errorf("message = %q", msg)
	}
}
