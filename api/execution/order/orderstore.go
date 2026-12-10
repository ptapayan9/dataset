package order

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

func dbLock(rc *reqctx.Context, jobID string, customerID, partID *string, createdBy string) (model.LockedOrder, error) {
	if _, err := rc.Tx().Exec(rc, `
		INSERT INTO manufacturing_order (id, source_id, customer_id, part_id, created_by)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (source_id) DO NOTHING`,
		xid.New().String(), jobID, customerID, partID, createdBy); err != nil {
		return model.LockedOrder{}, err
	}
	var o model.LockedOrder
	err := rc.Tx().QueryRow(rc, `SELECT id, customer_id, part_id, last_event_at FROM manufacturing_order WHERE source_id = $1 FOR UPDATE`, jobID).
		Scan(&o.ID, &o.CustomerID, &o.PartID, &o.LastEventAt)
	return o, err
}

func dbInsertEvent(rc *reqctx.Context, orderID, eventID string, actorID *string, e model.Event, createdBy string) (bool, error) {
	tag, err := rc.Tx().Exec(rc, `
		INSERT INTO manufacturing_order_event
			(id, source_id, order_id, event, machine_id, actor_id, quantity, occurred_at, payload, payload_hash, created_by)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11)
		ON CONFLICT (source_id) DO NOTHING`,
		xid.New().String(), e.XID, orderID, eventID, e.MachineID, actorID, e.Quantity, e.Timestamp, e.Raw, e.Hash, createdBy)
	return tag.RowsAffected() == 1, err
}

func dbStoredHash(rc *reqctx.Context, xid string) (string, error) {
	var h string
	err := rc.Tx().QueryRow(rc, `SELECT payload_hash FROM manufacturing_order_event WHERE source_id = $1`, xid).Scan(&h)
	return h, err
}

func dbSetTargets(rc *reqctx.Context, orderID string, customerID, partID *string, e model.Event, meta []byte) error {
	_, err := rc.Tx().Exec(rc, `
		UPDATE manufacturing_order SET
			customer_id = COALESCE(customer_id, $2), part_id = COALESCE(part_id, $3),
			target_due = $4, target_quantity = $5, unit_price_estimate = $6, metadata = metadata || $7
		WHERE id = $1`,
		orderID, customerID, partID, e.TargetDueAt, e.TargetQuantity, e.UnitPriceEstimate, meta)
	return err
}

func dbFillPlaceholder(rc *reqctx.Context, orderID string, customerID, partID *string) error {
	_, err := rc.Tx().Exec(rc, `UPDATE manufacturing_order SET customer_id = COALESCE(customer_id, $2), part_id = COALESCE(part_id, $3) WHERE id = $1`,
		orderID, customerID, partID)
	return err
}

func dbSetState(rc *reqctx.Context, orderID string, state model.OrderState, eventID string, at time.Time) error {
	_, err := rc.Tx().Exec(rc, `UPDATE manufacturing_order SET state = $2, last_event = $3, last_event_at = $4 WHERE id = $1`,
		orderID, string(state), eventID, at)
	return err
}

// dbGet reads the order with names from the event, customer and part tables
// (read-only joins; order writes only its own tables).
func dbGet(rc *reqctx.Context, jobID string) (model.OrderView, string, bool, error) {
	var o model.OrderView
	var orderID string
	err := rc.Tx().QueryRow(rc, `
		SELECT o.id, o.source_id, o.state, e.name, o.last_event_at, c.source_id, p.source_id,
		       o.target_due, o.target_quantity::float8, o.unit_price_estimate::float8, o.metadata
		FROM manufacturing_order o
		LEFT JOIN event e ON e.id = o.last_event
		LEFT JOIN customer c ON c.id = o.customer_id
		LEFT JOIN part p ON p.id = o.part_id
		WHERE o.source_id = $1`, jobID).
		Scan(&orderID, &o.JobID, &o.State, &o.LastEvent, &o.LastEventAt, &o.CustomerID, &o.PartID,
			&o.TargetDue, &o.TargetQuantity, &o.UnitPriceEstimate, &o.Metadata)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.OrderView{}, "", false, nil
	}
	return o, orderID, err == nil, err
}

func dbEvents(rc *reqctx.Context, orderID string) ([]model.OrderEvent, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT me.source_id, e.name, me.machine_id, me.quantity::float8, me.occurred_at
		FROM manufacturing_order_event me JOIN event e ON e.id = me.event
		WHERE me.order_id = $1 ORDER BY me.occurred_at, me.source_id`, orderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[model.OrderEvent])
}

func dbComponents(rc *reqctx.Context, orderID string) ([]model.ComponentSummary, error) {
	rows, err := rc.Tx().Query(rc, `
		SELECT p.source_id,
		       count(*) FILTER (WHERE c.status = 'passed'),
		       count(*) FILTER (WHERE c.status = 'failed'),
		       count(*) FILTER (WHERE c.status = 'open'),
		       count(*) FILTER (WHERE c.status = 'missing_start')
		FROM cycle c JOIN part p ON p.id = c.component_part_id
		WHERE c.order_id = $1 GROUP BY p.source_id ORDER BY p.source_id`, orderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[model.ComponentSummary])
}
