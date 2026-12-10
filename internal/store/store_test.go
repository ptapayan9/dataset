package store

import (
	"context"
	"testing"

	"github.com/ptapayan9/dataset/internal/plc"
)

func TestNewLoadsRegistry(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	reg, err := s.Registry(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := plc.DefaultTypes()
	if len(reg) != len(want) {
		t.Fatalf("registry has %d types, want %d", len(reg), len(want))
	}
	for _, typ := range want {
		if _, ok := reg[typ]; !ok {
			t.Errorf("registry missing %s", typ)
		}
	}
	var admins int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM actor WHERE source_id = 'admin'`).Scan(&admins); err != nil {
		t.Fatal(err)
	}
	if admins != 1 {
		t.Fatalf("admin actors = %d, want 1", admins)
	}
}
