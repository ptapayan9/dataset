package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ptapayan9/dataset/internal/plc"
)

const defaultTestDSN = "postgres://mes:mes@localhost:5432/mes_test?sslmode=disable"

var testWindow = plc.Window{Min: 5 * time.Minute, Max: 15 * time.Minute}

// newTestStore opens the test database, skipping when it isn't reachable
// (failing instead when MES_REQUIRE_DB is set), and
// empties every table except the event registry.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("MES_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = defaultTestDSN
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, dsn, 30, testWindow)
	if err != nil {
		if os.Getenv("MES_REQUIRE_DB") != "" {
			t.Fatalf("test database unavailable: %v", err)
		}
		t.Skipf("test database unavailable: %v", err)
	}
	t.Cleanup(s.Close)
	_, err = s.pool.Exec(ctx, `TRUNCATE cycle, manufacturing_order_event, ingest_fault, manufacturing_order, part, customer, actor CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if err := s.seed(ctx); err != nil {
		t.Fatalf("reseed: %v", err)
	}
	return s
}
