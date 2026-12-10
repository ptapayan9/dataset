// Package testdb gives each test package its own Postgres schema in the test
// database, so packages can run in parallel without touching each other's data.
package testdb

import (
	"context"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/ptapayan9/dataset/db"
	"github.com/ptapayan9/dataset/lib/datastore"
)

const (
	defaultDSN  = "postgres://mes:mes@localhost:5432/mes_test?sslmode=disable"
	openTimeout = 15 * time.Second
	maxConns    = 30
	// schemaPrefix keeps test schemas apart from real ones and from SQL keywords.
	schemaPrefix = "t_"
)

var validSchema = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// New returns a pool on a migrated schema with every table emptied except the
// seeded event registry and admin actor. Skips when Postgres is unreachable,
// unless MES_REQUIRE_DB is set.
func New(t *testing.T, schema string) *datastore.DB {
	t.Helper()
	if !validSchema.MatchString(schema) {
		t.Fatalf("testdb: invalid schema name %q", schema)
	}
	schema = schemaPrefix + schema // prefix avoids reserved words such as "order"
	dsn := os.Getenv("MES_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = defaultDSN
	}
	ctx, cancel := context.WithTimeout(context.Background(), openTimeout)
	defer cancel()

	admin, err := datastore.Open(ctx, dsn, 1)
	if err != nil {
		if os.Getenv("MES_REQUIRE_DB") != "" {
			t.Fatalf("test database unavailable: %v", err)
		}
		t.Skipf("test database unavailable: %v", err)
	}
	_, err = admin.Pool.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS `+schema)
	admin.Close()
	if err != nil {
		t.Fatalf("testdb: create schema: %v", err)
	}

	d, err := datastore.Open(ctx, dsn+"&search_path="+schema, maxConns)
	if err != nil {
		t.Fatalf("testdb: open schema: %v", err)
	}
	t.Cleanup(d.Close)
	sqlDB := d.SQL()
	defer sqlDB.Close()
	if err := db.Up(ctx, sqlDB); err != nil {
		t.Fatalf("testdb: migrate: %v", err)
	}
	if _, err := d.Pool.Exec(ctx, `
		TRUNCATE cycle, manufacturing_order_event, ingest_fault, manufacturing_order, part, customer, benchmark_run, trace CASCADE;
		DELETE FROM actor WHERE source_id <> 'admin';`); err != nil {
		t.Fatalf("testdb: reset: %v", err)
	}
	return d
}
