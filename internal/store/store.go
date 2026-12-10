// Package store persists PLC events in Postgres.
package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/internal/plc"
)

//go:embed migrations/*.sql
var migrations embed.FS

const (
	// createdBySystem marks rows the service creates on its own behalf.
	createdBySystem = "system"
	adminActor      = "admin"
	// migrationLockKey serialises concurrent migrators (several servers or test packages).
	migrationLockKey = 7_301_001
)

// Store is the Postgres-backed persistence for PLC events.
type Store struct {
	pool     *pgxpool.Pool
	window   plc.Window
	dsn      string
	eventIDs map[plc.EventType]string // registry name → event.id, loaded at Open
}

// Open connects, applies pending migrations and seeds the event registry.
func Open(ctx context.Context, dsn string, maxConns int32, w plc.Window) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("store: parse dsn: %w", err)
	}
	cfg.MaxConns = maxConns
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	s := &Store{pool: pool, window: w, dsn: dsn}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	if err := s.migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.seed(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.loadEventIDs(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the connection pool.
func (s *Store) Close() { s.pool.Close() }

// Ping checks the database is reachable.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) migrate(ctx context.Context) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("store: list migrations: %w", err)
	}
	sort.Strings(names)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLockKey); err != nil {
			return fmt.Errorf("store: migration lock: %w", err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return fmt.Errorf("store: create schema_migrations: %w", err)
		}
		for _, name := range names {
			version := strings.TrimSuffix(strings.TrimPrefix(name, "migrations/"), ".sql")
			var applied bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&applied); err != nil {
				return fmt.Errorf("store: check migration %s: %w", version, err)
			}
			if applied {
				continue
			}
			sql, err := migrations.ReadFile(name)
			if err != nil {
				return fmt.Errorf("store: read migration %s: %w", version, err)
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("store: apply migration %s: %w", version, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
				return fmt.Errorf("store: record migration %s: %w", version, err)
			}
		}
		return nil
	})
}

func (s *Store) seed(ctx context.Context) error {
	batch := &pgx.Batch{}
	for _, typ := range plc.DefaultTypes() {
		batch.Queue(`INSERT INTO event (id, name, created_by) VALUES ($1, $2, $3) ON CONFLICT (name) DO NOTHING`,
			xid.New().String(), string(typ), createdBySystem)
	}
	batch.Queue(`INSERT INTO actor (id, source_id, username, created_by) VALUES ($1, $2, $2, $3) ON CONFLICT (source_id) DO NOTHING`,
		xid.New().String(), adminActor, createdBySystem)
	if err := s.pool.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("store: seed: %w", err)
	}
	return nil
}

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
