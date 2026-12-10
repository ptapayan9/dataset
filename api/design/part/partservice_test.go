package part_test

import (
	"context"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"
)

func inTx(t *testing.T, db *datastore.DB, fn func(rc *reqctx.Context) error) {
	t.Helper()
	err := db.InTx(context.Background(), pgx.TxOptions{}, func(tx pgx.Tx) error {
		return fn(reqctx.New(context.Background(), "req", nil, nil).WithTx(tx))
	})
	if err != nil {
		t.Error(err)
	}
}

func TestFindOrCreateConcurrentFirstSight(t *testing.T) {
	db := testdb.New(t, "part")
	s := part.NewService()
	ids := make(chan string, 20)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			inTx(t, db, func(rc *reqctx.Context) error {
				id, err := s.FindOrCreate(rc, "part_x", "carbon", nil, "test")
				if err == nil {
					ids <- *id
				}
				return err
			})
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		seen[id] = true
	}
	var rows int
	if err := db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM part WHERE source_id = 'part_x'`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || len(seen) != 1 {
		t.Fatalf("rows = %d, distinct ids = %d", rows, len(seen))
	}
}

func TestComponentHasParent(t *testing.T) {
	db := testdb.New(t, "part")
	s := part.NewService()
	inTx(t, db, func(rc *reqctx.Context) error {
		parent, err := s.FindOrCreate(rc, "part_1", "carbon", nil, "test")
		if err != nil {
			return err
		}
		child, err := s.FindOrCreate(rc, "part_1-c01", "carbon", parent, "test")
		if err != nil {
			return err
		}
		var got string
		if err := rc.Tx().QueryRow(rc, `SELECT parent_part_id FROM part WHERE id = $1`, *child).Scan(&got); err != nil {
			return err
		}
		if got != *parent {
			t.Fatalf("parent = %q, want %q", got, *parent)
		}
		return nil
	})
}

func TestEmptySourceIDReturnsNil(t *testing.T) {
	db := testdb.New(t, "part")
	inTx(t, db, func(rc *reqctx.Context) error {
		id, err := part.NewService().FindOrCreate(rc, "", "", nil, "test")
		if id != nil {
			t.Fatalf("id = %v", *id)
		}
		return err
	})
}

func TestLookupNeverCreates(t *testing.T) {
	db := testdb.New(t, "part")
	s := part.NewService()
	inTx(t, db, func(rc *reqctx.Context) error {
		if _, err := s.FindOrCreate(rc, "part_1", "carbon", nil, "test"); err != nil {
			return err
		}
		id, found, err := s.Lookup(rc, "part_1")
		if err != nil || !found || id == "" {
			t.Fatalf("known part: id %q found %v err %v", id, found, err)
		}
		_, found, err = s.Lookup(rc, "part_9999")
		if err != nil || found {
			t.Fatalf("unknown part: found %v err %v", found, err)
		}
		var n int
		if err := rc.Tx().QueryRow(rc, `SELECT count(*) FROM part WHERE source_id = 'part_9999'`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("lookup created a row (n=%d err=%v)", n, err)
		}
		return nil
	})
}
