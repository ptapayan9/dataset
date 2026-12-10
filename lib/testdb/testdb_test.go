package testdb_test

import (
	"context"
	"testing"

	"github.com/ptapayan9/dataset/lib/testdb"
)

func TestSchemasAreIsolated(t *testing.T) {
	ctx := context.Background()
	a := testdb.New(t, "iso_a")
	b := testdb.New(t, "iso_b")
	if _, err := a.Pool.Exec(ctx, `INSERT INTO customer (id, source_id, name, created_by) VALUES ('c1', 'cust_iso', 'cust_iso', 'test')`); err != nil {
		t.Fatal(err)
	}
	var inA, inB int
	if err := a.Pool.QueryRow(ctx, `SELECT count(*) FROM customer`).Scan(&inA); err != nil {
		t.Fatal(err)
	}
	if err := b.Pool.QueryRow(ctx, `SELECT count(*) FROM customer`).Scan(&inB); err != nil {
		t.Fatal(err)
	}
	if inA != 1 || inB != 0 {
		t.Fatalf("customers: a=%d b=%d", inA, inB)
	}
}

func TestNewResetsData(t *testing.T) {
	ctx := context.Background()
	a := testdb.New(t, "iso_reset")
	if _, err := a.Pool.Exec(ctx, `INSERT INTO customer (id, source_id, name, created_by) VALUES ('c1', 'x', 'x', 'test')`); err != nil {
		t.Fatal(err)
	}
	again := testdb.New(t, "iso_reset")
	count := func(sql string) int {
		var n int
		if err := again.Pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	customers := count(`SELECT count(*) FROM customer`)
	admins := count(`SELECT count(*) FROM actor WHERE source_id = 'admin'`)
	types := count(`SELECT count(*) FROM event`)
	if customers != 0 || admins != 1 || types != 15 {
		t.Fatalf("after reset: customers=%d admins=%d types=%d", customers, admins, types)
	}
}
