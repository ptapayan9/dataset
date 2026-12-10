package event_test

import (
	"context"
	"testing"

	"github.com/ptapayan9/dataset/api/design/event"
	"github.com/ptapayan9/dataset/lib/testdb"
	"github.com/ptapayan9/dataset/model"
)

func TestRegistryHas15Types(t *testing.T) {
	s, err := event.NewService(context.Background(), testdb.New(t, "event"))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(s.Registry()); n != 15 {
		t.Fatalf("registry has %d types", n)
	}
	id, ok := s.ID(model.TypeCycleStart)
	if !ok || id == "" {
		t.Fatalf("cycle_start id = %q, %v", id, ok)
	}
	if _, ok := s.ID("cycle_paused"); ok {
		t.Fatal("unknown type must not resolve")
	}
}
