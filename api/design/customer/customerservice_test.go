package customer_test

import (
	"context"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/api/design/customer"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"
)

func TestFindOrCreateConcurrentFirstSight(t *testing.T) {
	db := testdb.New(t, "customer")
	s := customer.NewService()
	ids := make(chan string, 20)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := db.InTx(context.Background(), pgx.TxOptions{}, func(tx pgx.Tx) error {
				rc := reqctx.New(context.Background(), "req", nil, nil).WithTx(tx)
				id, err := s.FindOrCreate(rc, "src_x", "test")
				if err == nil && id != nil {
					ids <- *id
				}
				return err
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		seen[id] = true
	}
	var rows int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM customer WHERE source_id = 'src_x'").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || len(seen) != 1 {
		t.Fatalf("rows = %d, distinct ids = %d", rows, len(seen))
	}
}

func TestEmptySourceIDReturnsNil(t *testing.T) {
	db := testdb.New(t, "customer")
	err := db.InTx(context.Background(), pgx.TxOptions{}, func(tx pgx.Tx) error {
		id, err := customer.NewService().FindOrCreate(reqctx.New(context.Background(), "r", nil, nil).WithTx(tx), "", "test")
		if id != nil {
			t.Fatalf("id = %v", *id)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
