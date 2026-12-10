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
	State             *string            `json:"state" extensions:"x-nullable"`
	LastEvent         *string            `json:"last_event" extensions:"x-nullable"`
	LastEventAt       *time.Time         `json:"last_event_at" extensions:"x-nullable"`
	CustomerID        *string            `json:"customer_id" extensions:"x-nullable"`
	PartID            *string            `json:"part_id" extensions:"x-nullable"`
	TargetDue         *time.Time         `json:"target_due" extensions:"x-nullable"`
	TargetQuantity    *float64           `json:"target_quantity" extensions:"x-nullable"`
	UnitPriceEstimate *float64           `json:"unit_price_estimate" extensions:"x-nullable"`
	Metadata          json.RawMessage    `json:"metadata" swaggertype:"object" extensions:"x-nullable"`
	Events            []OrderEvent       `json:"events"`
	Components        []ComponentSummary `json:"components"`
}

// OrderEvent is one history row of an order.
type OrderEvent struct {
	XID        string    `json:"xid"`
	EventType  string    `json:"event_type"`
	MachineID  *string   `json:"machine_id" extensions:"x-nullable"`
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

// MasterData is reference data loaded from an ERP/PLM export: customers, and
// parts with their components. Ingest rejects events that refer to anything else.
type MasterData struct {
	Customers []string     `json:"customers"`
	Parts     []MasterPart `json:"parts"`
}

// MasterPart is a part number, its material and its component part numbers.
type MasterPart struct {
	PartID     string   `json:"part_id"`
	Material   string   `json:"material"`
	Components []string `json:"components"`
}

// MasterLoadResult counts what a master-data load wrote (existing rows are kept).
type MasterLoadResult struct {
	Customers  int `json:"customers"`
	Parts      int `json:"parts"`
	Components int `json:"components"`
}
