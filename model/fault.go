package model

import "github.com/ptapayan9/dataset/lib/errorhandler"

// Fault is a soft fault: recorded, but the line is still accepted.
type Fault struct {
	Code   errorhandler.Code `json:"code"`
	Detail string            `json:"detail"`
}

// FaultCount is how many ingest faults have a given code.
type FaultCount struct {
	Code  errorhandler.Code `json:"code"`
	Count int               `json:"count"`
}
