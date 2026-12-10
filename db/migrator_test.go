package db_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver

	"github.com/ptapayan9/dataset/db"
)

const defaultTestDSN = "postgres://mes:mes@localhost:5432/mes_test?sslmode=disable"

// freshSchema drops and recreates schema in the test database and returns a
// connection whose search_path is that schema.
func freshSchema(t *testing.T, schema string) *sql.DB {
	t.Helper()
	dsn := os.Getenv("MES_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = defaultTestDSN
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if err := admin.Ping(); err != nil {
		if os.Getenv("MES_REQUIRE_DB") != "" {
			t.Fatalf("test database unavailable: %v", err)
		}
		t.Skipf("test database unavailable: %v", err)
	}
	if _, err := admin.Exec(`DROP SCHEMA IF EXISTS ` + schema + ` CASCADE; CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("pgx", dsn+"&search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestUpIdempotentAndSeeds(t *testing.T) {
	conn := freshSchema(t, "migrator_seed")
	ctx := context.Background()
	for range 2 {
		if err := db.Up(ctx, conn); err != nil {
			t.Fatalf("Up: %v", err)
		}
	}
	var types, admins int
	if err := conn.QueryRow(`SELECT count(*) FROM event`).Scan(&types); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(`SELECT count(*) FROM actor WHERE source_id = 'admin'`).Scan(&admins); err != nil {
		t.Fatal(err)
	}
	if types != 15 || admins != 1 {
		t.Fatalf("event types = %d, admins = %d", types, admins)
	}
	var cycleStart int
	if err := conn.QueryRow(`SELECT count(*) FROM event WHERE name = 'cycle_start'`).Scan(&cycleStart); err != nil || cycleStart != 1 {
		t.Fatalf("cycle_start registered = %d err=%v", cycleStart, err)
	}
}

func TestUpRefusesLegacySchema(t *testing.T) {
	conn := freshSchema(t, "migrator_legacy")
	if _, err := conn.Exec(`CREATE TABLE schema_migrations (version text PRIMARY KEY); CREATE TABLE actor (id text)`); err != nil {
		t.Fatal(err)
	}
	err := db.Up(context.Background(), conn)
	if !errors.Is(err, db.ErrLegacySchema) || !strings.Contains(err.Error(), "docker compose down -v") {
		t.Fatalf("err = %v, want ErrLegacySchema mentioning docker compose down -v", err)
	}
}
