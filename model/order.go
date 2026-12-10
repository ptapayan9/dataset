package model

import (
	"encoding/json"
	"time"
)

// OrderState is the state of a manufacturing order, owned by the service.
type OrderState string

const (
	StateWIP       OrderState = "WIP"
	StateCompleted OrderState = "COMPLETED"
	StateScrap     OrderState = "SCRAP"
	StateHoldNC    OrderState = "HOLD_NC"
)

// LockedOrder is an order row held under a row lock for one ingested line.
type LockedOrder struct {
	ID          string
	CustomerID  *string
	PartID      *string
	LastEventAt *time.Time
}

// OrderView is an order with its history and per-component cycle results.
type OrderView struct {
	JobID             string             `json:"job_id"`
	State             *string            `json:"state"`
	LastEvent         *string            `json:"last_event"`
	LastEventAt       *time.Time         `json:"last_event_at"`
	CustomerID        *string            `json:"customer_id"`
	PartID            *string            `json:"part_id"`
	TargetDue         *time.Time         `json:"target_due"`
	TargetQuantity    *float64           `json:"target_quantity"`
	UnitPriceEstimate *float64           `json:"unit_price_estimate"`
	Metadata          json.RawMessage    `json:"metadata"`
	Events            []OrderEvent       `json:"events"`
	Components        []ComponentSummary `json:"components"`
}

// OrderEvent is one history row of an order.
type OrderEvent struct {
	XID        string    `json:"xid"`
	EventType  string    `json:"event_type"`
	MachineID  *string   `json:"machine_id"`
	Quantity   float64   `json:"quantity"`
	OccurredAt time.Time `json:"occurred_at"`
}

// ComponentSummary is a component's cycle results across an order's lifetime.
type ComponentSummary struct {
	ComponentID  string `json:"component_id"`
	Passed       int    `json:"passed"`
	Failed       int    `json:"failed"`
	Open         int    `json:"open"`
	MissingStart int    `json:"missing_start"`
}
