// Package db owns the database schema: goose migrations and the migrator.
// Application code never edits schema; it calls Up at start-up.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

// ErrLegacySchema means the database was created by the pre-goose migrator.
var ErrLegacySchema = errors.New("db: database has the old schema_migrations table; reset it once with `docker compose down -v && docker compose up -d`")

// Up applies every pending migration. It is safe to call on every start.
func Up(ctx context.Context, conn *sql.DB) error {
	var legacy, gooseTable sql.NullString
	if err := conn.QueryRowContext(ctx, `SELECT to_regclass('schema_migrations')::text, to_regclass('goose_db_version')::text`).
		Scan(&legacy, &gooseTable); err != nil {
		return fmt.Errorf("db: inspect schema: %w", err)
	}
	if legacy.Valid && !gooseTable.Valid {
		return ErrLegacySchema
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, mustSub(migrations, "migrations"))
	if err != nil {
		return fmt.Errorf("db: migrations: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("db: migrate up: %w", err)
	}
	return nil
}

func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(err) // dir is a compile-time constant embedded above; failure is a programmer bug
	}
	return sub
}
