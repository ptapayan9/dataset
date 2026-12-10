package store

import (
	"context"
	"testing"
	"time"

	"github.com/ptapayan9/dataset/internal/plc"
	"github.com/ptapayan9/dataset/lib/testdb"
)

var testWindow = plc.Window{Min: 5 * time.Minute, Max: 15 * time.Minute}

// newTestStore returns a Store on this package's own, freshly reset test schema.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(context.Background(), testdb.New(t, "store"), testWindow)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
