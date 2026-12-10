// Package store persists PLC events in Postgres.
package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ptapayan9/dataset/api/design/actor"
	"github.com/ptapayan9/dataset/api/design/customer"
	"github.com/ptapayan9/dataset/api/design/event"
	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/api/quality/fault"
	"github.com/ptapayan9/dataset/db"
	"github.com/ptapayan9/dataset/internal/plc"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/reqctx"
)

const (
	// createdBySystem marks rows the service creates on its own behalf.
	createdBySystem = "system"
)

// Store is the Postgres-backed persistence for PLC events.
type Store struct {
	pool      *pgxpool.Pool
	window    plc.Window
	events    event.Service
	customers customer.Service
	parts     part.Service
	actors    actor.Service
	faults    fault.Service
	cycles    cycle.Service
	orders    order.Service
}

// Open connects, applies pending migrations (db module) and loads the registry.
func Open(ctx context.Context, dsn string, maxConns int32, w plc.Window) (*Store, error) {
	d, err := datastore.Open(ctx, dsn, maxConns)
	if err != nil {
		return nil, err
	}
	sqlDB := d.SQL()
	defer sqlDB.Close()
	if err := db.Up(ctx, sqlDB); err != nil {
		d.Close()
		return nil, err
	}
	s, err := New(ctx, d, w)
	if err != nil {
		d.Close()
		return nil, err
	}
	return s, nil
}

// New builds a Store on an already-migrated database.
func New(ctx context.Context, d *datastore.DB, w plc.Window) (*Store, error) {
	events, err := event.NewService(ctx, d)
	if err != nil {
		return nil, err
	}
	return &Store{pool: d.Pool, window: w, events: events,
		customers: customer.NewService(), parts: part.NewService(), actors: actor.NewService(),
		faults: fault.NewService(d), cycles: cycle.NewService(part.NewService(), w), orders: order.NewService()}, nil
}

// Close releases the connection pool.
func (s *Store) Close() { s.pool.Close() }

// Ping checks the database is reachable.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Registry returns the event types stored in the event table.
func (s *Store) Registry(context.Context) (plc.Registry, error) {
	return s.events.Registry(), nil
}

// readTx runs fn in a read-only transaction (bridge for the old read path).
func (s *Store) readTx(ctx context.Context, fn func(rc *reqctx.Context) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return fn(reqctx.New(ctx, "", nil, nil).WithTx(tx))
	})
}
