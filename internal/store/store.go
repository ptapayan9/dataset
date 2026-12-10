// Package store persists PLC events in Postgres.
package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ptapayan9/dataset/db"
	"github.com/ptapayan9/dataset/internal/plc"
	"github.com/ptapayan9/dataset/lib/datastore"
)

const (
	// createdBySystem marks rows the service creates on its own behalf.
	createdBySystem = "system"
)

// Store is the Postgres-backed persistence for PLC events.
type Store struct {
	pool     *pgxpool.Pool
	window   plc.Window
	eventIDs map[plc.EventType]string // registry name → event.id, loaded at New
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
	s := &Store{pool: d.Pool, window: w}
	if err := s.loadEventIDs(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Close releases the connection pool.
func (s *Store) Close() { s.pool.Close() }

// Ping checks the database is reachable.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) loadEventIDs(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `SELECT name, id FROM event`)
	if err != nil {
		return fmt.Errorf("store: load event ids: %w", err)
	}
	defer rows.Close()
	s.eventIDs = map[plc.EventType]string{}
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			return fmt.Errorf("store: load event ids: %w", err)
		}
		s.eventIDs[plc.EventType(name)] = id
	}
	return rows.Err()
}

// Registry returns the event types stored in the event table.
func (s *Store) Registry(ctx context.Context) (plc.Registry, error) {
	rows, err := s.pool.Query(ctx, `SELECT name FROM event`)
	if err != nil {
		return nil, fmt.Errorf("store: load registry: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("store: load registry: %w", err)
	}
	reg := make(plc.Registry, len(names))
	for _, n := range names {
		reg[plc.EventType(n)] = struct{}{}
	}
	return reg, nil
}
