// Package order owns manufacturing orders: the single source of truth for a
// job's state, and the history of every accepted PLC event for it.
package order

import (
	"encoding/json"
	"fmt"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// Service manages orders and their event history.
type Service interface {
	// Lock returns the order row for jobID on rc.Tx(), creating a placeholder
	// if this is the first event for the job, and holds a row lock until commit.
	Lock(rc *reqctx.Context, jobID string, customerID, partID *string, createdBy string) (model.LockedOrder, error)
	// RecordEvent appends the event to the order's history. inserted is false
	// when the xid already exists; storedHash is then the first copy's hash.
	RecordEvent(rc *reqctx.Context, o model.LockedOrder, eventID string, actorID *string, e model.Event, createdBy string) (inserted bool, storedHash string, err error)
	// Apply updates the order from the event (targets on job_created, state by
	// NextState) and returns part/customer mismatch faults. A late event never
	// moves state backwards.
	Apply(rc *reqctx.Context, o model.LockedOrder, e model.Event, eventID string, customerID, partID *string) ([]model.Fault, error)
	// Get returns the order view, wrapping errorhandler.ErrNotFound if absent.
	Get(rc *reqctx.Context, jobID string) (model.OrderView, error)
}

// errNotFound keeps MES-1's client message; it still matches errorhandler.ErrNotFound.
var errNotFound = &errorhandler.Error{Code: errorhandler.CodeNotFound, Message: "order not found", Err: errorhandler.ErrNotFound}

type service struct{}

// NewService returns the order service.
func NewService() Service { return service{} }

// NextState returns the order state an event moves the order to. ok is false
// for informational and cycle/inspection events, which never change order state.
func NextState(e model.Event) (state model.OrderState, ok bool) {
	switch e.Type {
	case model.TypeJobCreated, model.TypeToolReady, model.TypeJobStarted, model.TypeJobUnblocked:
		return model.StateWIP, true
	case model.TypeJobBlocked, model.TypeJobHold:
		return model.StateHoldNC, true
	case model.TypeJobCompleted:
		if good, isNum := e.Metadata["good_quantity"].(float64); isNum && good == 0 {
			return model.StateScrap, true
		}
		return model.StateCompleted, true
	}
	return "", false
}

func (service) Lock(rc *reqctx.Context, jobID string, customerID, partID *string, createdBy string) (model.LockedOrder, error) {
	o, err := dbLock(rc, jobID, customerID, partID, createdBy)
	if err != nil {
		return model.LockedOrder{}, fmt.Errorf("order %s: lock: %w", jobID, err)
	}
	return o, nil
}

func (service) RecordEvent(rc *reqctx.Context, o model.LockedOrder, eventID string, actorID *string, e model.Event, createdBy string) (bool, string, error) {
	inserted, err := dbInsertEvent(rc, o.ID, eventID, actorID, e, createdBy)
	if err != nil {
		return false, "", fmt.Errorf("order %s: record %s: %w", e.JobID, e.XID, err)
	}
	if inserted {
		return true, "", nil
	}
	hash, err := dbStoredHash(rc, e.XID)
	if err != nil {
		return false, "", fmt.Errorf("order %s: load duplicate %s: %w", e.JobID, e.XID, err)
	}
	return false, hash, nil
}

func (service) Apply(rc *reqctx.Context, o model.LockedOrder, e model.Event, eventID string, customerID, partID *string) ([]model.Fault, error) {
	faults := mismatchFaults(e, o, customerID, partID)
	switch {
	case e.Type == model.TypeJobCreated:
		meta, err := metadata(e)
		if err != nil {
			return nil, fmt.Errorf("order %s: metadata: %w", e.JobID, err)
		}
		if err := dbSetTargets(rc, o.ID, customerID, partID, e, meta); err != nil {
			return nil, fmt.Errorf("order %s: targets: %w", e.JobID, err)
		}
	case (o.CustomerID == nil && customerID != nil) || (o.PartID == nil && partID != nil):
		// Placeholder created by an event without customer/part: fill in from this one.
		if err := dbFillPlaceholder(rc, o.ID, customerID, partID); err != nil {
			return nil, fmt.Errorf("order %s: fill: %w", e.JobID, err)
		}
	}

	state, changes := NextState(e)
	if !changes || (o.LastEventAt != nil && e.Timestamp.Before(*o.LastEventAt)) {
		return faults, nil // informational, or late: stored as history, never moves state back
	}
	if err := dbSetState(rc, o.ID, state, eventID, e.Timestamp); err != nil {
		return nil, fmt.Errorf("order %s: state: %w", e.JobID, err)
	}
	return faults, nil
}

func (service) Get(rc *reqctx.Context, jobID string) (model.OrderView, error) {
	o, orderID, found, err := dbGet(rc, jobID)
	if err != nil {
		return model.OrderView{}, fmt.Errorf("get order %s: %w", jobID, err)
	}
	if !found {
		return model.OrderView{}, fmt.Errorf("get order %s: %w", jobID, errNotFound)
	}
	if o.Events, err = dbEvents(rc, orderID); err != nil {
		return model.OrderView{}, fmt.Errorf("get order %s events: %w", jobID, err)
	}
	if o.Components, err = dbComponents(rc, orderID); err != nil {
		return model.OrderView{}, fmt.Errorf("get order %s components: %w", jobID, err)
	}
	return o, nil
}

func mismatchFaults(e model.Event, o model.LockedOrder, customerID, partID *string) []model.Fault {
	var faults []model.Fault
	if partID != nil && o.PartID != nil && *partID != *o.PartID {
		faults = append(faults, model.Fault{Code: errorhandler.CodePartMismatch, Detail: fmt.Sprintf("event part %s differs from order %s", e.PartID, e.JobID)})
	}
	if customerID != nil && o.CustomerID != nil && *customerID != *o.CustomerID {
		faults = append(faults, model.Fault{Code: errorhandler.CodeCustomerMismatch, Detail: fmt.Sprintf("event customer %s differs from order %s", e.CustomerID, e.JobID)})
	}
	return faults
}

// metadata is the job_created metadata blob: customer priority/facility plus
// the PLC's metadata, minus fields that have their own columns.
func metadata(e model.Event) ([]byte, error) {
	meta := make(map[string]any, len(e.Metadata)+2)
	for k, v := range e.Metadata {
		meta[k] = v
	}
	delete(meta, "unit_price_estimate")
	if e.Customer.Priority != "" {
		meta["priority"] = e.Customer.Priority
	}
	if e.Customer.Facility != "" {
		meta["facility"] = e.Customer.Facility
	}
	return json.Marshal(meta)
}
