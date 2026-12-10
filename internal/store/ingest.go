package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/internal/plc"
)

// Outcome is what happened to an accepted (non-rejected) line.
type Outcome string

const (
	OutcomeAccepted  Outcome = "accepted"
	OutcomeDuplicate Outcome = "duplicate"
)

// LineResult reports an ingested line and every soft fault recorded for it.
type LineResult struct {
	Outcome Outcome
	Faults  []plc.Fault
}

type lockedOrder struct {
	id          string
	customerID  *string
	partID      *string
	lastEventAt *time.Time
}

// IngestLine stores one validated PLC line in a single transaction. The order
// row is locked for the duration, so concurrent lines for the same job apply
// one at a time; lines for different jobs never block each other.
// A same-xid line with a different payload returns *plc.Error CodeDuplicateConflict.
func (s *Store) IngestLine(ctx context.Context, requestID string, e plc.Event, faults []plc.Fault) (LineResult, error) {
	eventID, ok := s.eventIDs[e.Type]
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
	customerID, err := findOrCreate(ctx, tx, `INSERT INTO customer (id, source_id, name, created_by) VALUES ($1, $2, $2, $3) ON CONFLICT (source_id) DO NOTHING`,
		`SELECT id FROM customer WHERE source_id = $1`, e.CustomerID, createdBy)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: customer: %w", e.XID, err)
	}
	partID, err := findOrCreate(ctx, tx, `INSERT INTO part (id, source_id, partnumber, material, created_by) VALUES ($1, $2, $2, NULLIF($4, ''), $3) ON CONFLICT (source_id) DO NOTHING`,
		`SELECT id FROM part WHERE source_id = $1`, e.PartID, createdBy, e.Material)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: part: %w", e.XID, err)
	}
	actorID, err := findOrCreate(ctx, tx, `INSERT INTO actor (id, source_id, username, created_by) VALUES ($1, $2, $2, $3) ON CONFLICT (source_id) DO NOTHING`,
		`SELECT id FROM actor WHERE source_id = $1`, e.ActorID, createdBySystem)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: actor: %w", e.XID, err)
	}

	order, err := lockOrder(ctx, tx, e.JobID, customerID, partID, createdBy)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: order: %w", e.XID, err)
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO manufacturing_order_event
			(id, source_id, order_id, event, machine_id, actor_id, quantity, occurred_at, payload, payload_hash, created_by)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11)
		ON CONFLICT (source_id) DO NOTHING`,
		xid.New().String(), e.XID, order.id, eventID, e.MachineID, actorID, e.Quantity, e.Timestamp, e.Raw, e.Hash, createdBy)
	if err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: insert event: %w", e.XID, err)
	}
	if tag.RowsAffected() == 0 {
		return s.handleDuplicate(ctx, tx, requestID, e)
	}

	faults = append(faults, mismatchFaults(e, order, customerID, partID)...)
	if err := applyOrderChanges(ctx, tx, e, order, eventID, customerID, partID); err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: update order: %w", e.XID, err)
	}
	if e.Type == plc.TypeCycleStart || e.Type == plc.TypeCycleCompleted {
		parentPartID := partID
		if parentPartID == nil {
			parentPartID = order.partID
		}
		cycleFaults, err := s.upsertCycle(ctx, tx, order.id, parentPartID, e, createdBy)
		if err != nil {
			return LineResult{}, fmt.Errorf("ingest %s: cycle: %w", e.XID, err)
		}
		faults = append(faults, cycleFaults...)
	}
	for _, f := range faults {
		if err := insertFault(ctx, tx, requestID, e.XID, f.Code, f.Detail, nil); err != nil {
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
	if err := insertFault(ctx, s.pool, requestID, sourceID, code, detail, raw); err != nil {
		return fmt.Errorf("record rejected: %w", err)
	}
	return nil
}

func (s *Store) handleDuplicate(ctx context.Context, tx pgx.Tx, requestID string, e plc.Event) (LineResult, error) {
	var storedHash string
	if err := tx.QueryRow(ctx, `SELECT payload_hash FROM manufacturing_order_event WHERE source_id = $1`, e.XID).Scan(&storedHash); err != nil {
		return LineResult{}, fmt.Errorf("ingest %s: load duplicate: %w", e.XID, err)
	}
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

// findOrCreate inserts a row keyed by source_id if missing and returns its id.
// Returns nil for an empty source id. Never takes a row lock, so many
// transactions can reference the same customer/part concurrently.
func findOrCreate(ctx context.Context, tx pgx.Tx, insertSQL, selectSQL, sourceID, createdBy string, extra ...any) (*string, error) {
	if sourceID == "" {
		return nil, nil
	}
	args := append([]any{xid.New().String(), sourceID, createdBy}, extra...)
	if _, err := tx.Exec(ctx, insertSQL, args...); err != nil {
		return nil, err
	}
	var id string
	if err := tx.QueryRow(ctx, selectSQL, sourceID).Scan(&id); err != nil {
		return nil, err
	}
	return &id, nil
}

// lockOrder returns the order row for jobID, creating a placeholder if this is
// the first event seen for the job, and holds a row lock until commit.
func lockOrder(ctx context.Context, tx pgx.Tx, jobID string, customerID, partID *string, createdBy string) (lockedOrder, error) {
	if _, err := tx.Exec(ctx, `
		INSERT INTO manufacturing_order (id, source_id, customer_id, part_id, created_by)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (source_id) DO NOTHING`,
		xid.New().String(), jobID, customerID, partID, createdBy); err != nil {
		return lockedOrder{}, err
	}
	var o lockedOrder
	err := tx.QueryRow(ctx, `SELECT id, customer_id, part_id, last_event_at FROM manufacturing_order WHERE source_id = $1 FOR UPDATE`, jobID).
		Scan(&o.id, &o.customerID, &o.partID, &o.lastEventAt)
	return o, err
}

func mismatchFaults(e plc.Event, o lockedOrder, customerID, partID *string) []plc.Fault {
	var faults []plc.Fault
	if partID != nil && o.partID != nil && *partID != *o.partID {
		faults = append(faults, plc.Fault{Code: plc.CodePartMismatch, Detail: fmt.Sprintf("event part %s differs from order %s", e.PartID, e.JobID)})
	}
	if customerID != nil && o.customerID != nil && *customerID != *o.customerID {
		faults = append(faults, plc.Fault{Code: plc.CodeCustomerMismatch, Detail: fmt.Sprintf("event customer %s differs from order %s", e.CustomerID, e.JobID)})
	}
	return faults
}

func applyOrderChanges(ctx context.Context, tx pgx.Tx, e plc.Event, o lockedOrder, eventID string, customerID, partID *string) error {
	if e.Type == plc.TypeJobCreated {
		meta, err := orderMetadata(e)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE manufacturing_order SET
				customer_id = COALESCE(customer_id, $2), part_id = COALESCE(part_id, $3),
				target_due = $4, target_quantity = $5, unit_price_estimate = $6, metadata = metadata || $7
			WHERE id = $1`,
			o.id, customerID, partID, e.TargetDueAt, e.TargetQuantity, e.UnitPriceEstimate, meta); err != nil {
			return err
		}
	} else if (o.customerID == nil && customerID != nil) || (o.partID == nil && partID != nil) {
		// Placeholder created by an event without customer/part: fill in from this one.
		if _, err := tx.Exec(ctx, `UPDATE manufacturing_order SET customer_id = COALESCE(customer_id, $2), part_id = COALESCE(part_id, $3) WHERE id = $1`,
			o.id, customerID, partID); err != nil {
			return err
		}
	}

	state, changes := plc.NextState(e)
	if !changes || (o.lastEventAt != nil && e.Timestamp.Before(*o.lastEventAt)) {
		return nil // informational, or late: stored as history, never moves state back
	}
	_, err := tx.Exec(ctx, `UPDATE manufacturing_order SET state = $2, last_event = $3, last_event_at = $4 WHERE id = $1`,
		o.id, string(state), eventID, e.Timestamp)
	return err
}

// orderMetadata is the job_created metadata blob: customer priority/facility
// plus the PLC's metadata, minus fields that have their own columns.
func orderMetadata(e plc.Event) ([]byte, error) {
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

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// insertFault records a fault. Rejected input is evidence, so it is made
// storable rather than refused: Postgres text/jsonb reject NUL and invalid
// UTF-8, and a fault that can't be written would fail the whole batch.
func insertFault(ctx context.Context, db execer, requestID, sourceID string, code plc.Code, detail string, raw []byte) error {
	var payload []byte
	if raw != nil {
		if json.Valid(raw) && utf8.Valid(raw) && !bytes.Contains(raw, []byte(`\u0000`)) {
			payload = raw
		} else {
			wrapped, err := json.Marshal(map[string]string{"raw": storable(strings.ReplaceAll(string(raw), `\u0000`, ""))})
			if err != nil {
				return err
			}
			payload = wrapped
		}
	}
	sourceID = storable(sourceID)
	if len(sourceID) > plc.MaxIDLength {
		sourceID = strings.ToValidUTF8(sourceID[:plc.MaxIDLength], "")
	}
	_, err := db.Exec(ctx, `INSERT INTO ingest_fault (id, request_id, source_id, code, detail, payload) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6)`,
		xid.New().String(), requestID, sourceID, string(code), storable(detail), payload)
	return err
}

// storable strips NUL bytes and replaces invalid UTF-8 so Postgres accepts the text.
func storable(s string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "\uFFFD")
}
