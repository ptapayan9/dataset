// Package datastore owns the Postgres connection pool and transaction helper.
package datastore

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

// DB is the shared connection pool.
type DB struct {
	Pool *pgxpool.Pool
}

// Open connects and pings.
func Open(ctx context.Context, dsn string, maxConns int32) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("datastore: parse dsn: %w", err)
	}
	cfg.MaxConns = maxConns
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("datastore: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("datastore: ping: %w", err)
	}
	return &DB{Pool: pool}, nil
}

// OpenSchema creates schema if needed and opens a pool whose search_path is it,
// so the same migrations and queries run against an isolated copy of the tables.
func OpenSchema(ctx context.Context, dsn, schema string, maxConns int32) (*DB, error) {
	admin, err := Open(ctx, dsn, 1)
	if err != nil {
		return nil, err
	}
	_, err = admin.Pool.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+pgx.Identifier{schema}.Sanitize())
	admin.Close()
	if err != nil {
		return nil, fmt.Errorf("datastore: create schema %s: %w", schema, err)
	}
	return Open(ctx, withSearchPath(dsn, schema), maxConns)
}

func withSearchPath(dsn, schema string) string {
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	return dsn + sep + "search_path=" + url.QueryEscape(schema)
}

// Close releases the pool.
func (d *DB) Close() { d.Pool.Close() }

// Ping checks the database is reachable.
func (d *DB) Ping(ctx context.Context) error { return d.Pool.Ping(ctx) }

// SQL returns a database/sql handle on the same pool, for goose.
func (d *DB) SQL() *sql.DB { return stdlib.OpenDBFromPool(d.Pool) }

// InTx runs fn in a transaction, committing if fn returns nil.
func (d *DB) InTx(ctx context.Context, opts pgx.TxOptions, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, d.Pool, opts, fn)
}
