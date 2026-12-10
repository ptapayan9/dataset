package model

import "github.com/ptapayan9/dataset/lib/errorhandler"

// ErrorBody is the body of every error response.
type ErrorBody struct {
	RequestID string            `json:"request_id"`
	Code      errorhandler.Code `json:"code"`
	Message   string            `json:"message"`
}

// Status is the body of the health endpoints.
type Status struct {
	Status string `json:"status"`
}
