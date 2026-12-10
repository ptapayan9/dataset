package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/internal/plc"
	"github.com/ptapayan9/dataset/lib/reqctx"
)

// IngestLine stores one validated PLC line in a single transaction. The order
// row is locked for the duration, so concurrent lines for the same job apply
// one at a time; lines for different jobs never block each other.
// A same-xid line with a different payload returns *plc.Error CodeDuplicateConflict.
func (s *Store) IngestLine(ctx context.Context, requestID string, e plc.Event, faults []plc.Fault) (LineResult, error) {
	eventID, ok := s.events.ID(e.Type)
	if !ok {
		return LineResult{}, fmt.Errorf("ingest %s: event type %s not in registry", e.XID, e.Type)
	}
	createdBy := createdBySystem
	if e.ActorID != "" {
		createdBy = e.ActorID
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: begin: %w", e.XID, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit

	// Lock order is always customer → part → actor → order, so concurrent
	// transactions cannot deadlock on these rows.
	rc := reqctx.New(ctx, requestID, nil, nil).WithTx(tx)
	customerID, err := s.customers.FindOrCreate(rc, e.CustomerID, createdBy)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: %w", e.XID, err)
	}
	partID, err := s.parts.FindOrCreate(rc, e.PartID, e.Material, nil, createdBy)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: %w", e.XID, err)
	}
	actorID, err := s.actors.FindOrCreate(rc, e.ActorID, createdBySystem)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: %w", e.XID, err)
	}

	order, err := s.orders.Lock(rc, e.JobID, customerID, partID, createdBy)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: %w", e.XID, err)
	}
	inserted, storedHash, err := s.orders.RecordEvent(rc, order, eventID, actorID, e, createdBy)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: %w", e.XID, err)
	}
	if !inserted {
		return s.handleDuplicate(ctx, tx, requestID, e, storedHash)
	}
	applyFaults, err := s.orders.Apply(rc, order, e, eventID, customerID, partID)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: %w", e.XID, err)
	}
	faults = append(faults, applyFaults...)
	if e.Type == plc.TypeCycleStart || e.Type == plc.TypeCycleCompleted {
		parentPartID := partID
		if parentPartID == nil {
			parentPartID = order.PartID
		}
		cycleFaults, err := s.upsertCycle(ctx, tx, order.ID, parentPartID, e, createdBy)
		if err != nil {
			return LineResult{}, fmt.Errorf("ingest %s: cycle: %w", e.XID, err)
		}
		faults = append(faults, cycleFaults...)
	}
	for _, f := range faults {
		if err := s.faults.Record(rc, requestID, e.XID, f.Code, f.Detail, nil); err != nil {
			return LineResult{}, fmt.Errorf("ingest %s: record fault: %w", e.XID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: commit: %w", e.XID, err)
	}
	return LineResult{Outcome: OutcomeAccepted, Faults: faults}, nil
}

// RecordRejected stores a hard-faulted line. raw is kept as JSON when valid,
// otherwise wrapped as {"raw": "<text>"} so even malformed input is evidence.
func (s *Store) RecordRejected(ctx context.Context, requestID, sourceID string, code plc.Code, detail string, raw []byte) error {
	if err := s.faults.Record(reqctx.New(ctx, requestID, nil, nil), requestID, sourceID, code, detail, raw); err != nil {
		return fmt.Errorf("record rejected: %w", err)
	}
	return nil
}

func (s *Store) handleDuplicate(ctx context.Context, tx pgx.Tx, requestID string, e plc.Event, storedHash string) (LineResult, error) {
	if err := tx.Rollback(ctx); err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: rollback: %w", e.XID, err)
	}
	if storedHash == e.Hash {
		return LineResult{Outcome: OutcomeDuplicate}, nil
	}
	if err := s.RecordRejected(ctx, requestID, e.XID, plc.CodeDuplicateConflict, "same xid, different payload; first kept", e.Raw); err != nil {
		return LineResult{}, err
	}
	return LineResult{}, &plc.Error{Code: plc.CodeDuplicateConflict, Field: "xid"}
}
