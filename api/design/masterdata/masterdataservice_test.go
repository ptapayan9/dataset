package masterdata_test

import (
	"context"
	"testing"

	"github.com/ptapayan9/dataset/api/design/customer"
	"github.com/ptapayan9/dataset/api/design/masterdata"
	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"
	"github.com/ptapayan9/dataset/model"
)

func TestLoadIsIdempotent(t *testing.T) {
	db := testdb.New(t, "masterdata")
	s := masterdata.NewService(db, customer.NewService(), part.NewService())
	md := model.MasterData{
		Customers: []string{"cust_a", "cust_b"},
		Parts:     []model.MasterPart{{PartID: "part_1", Material: "carbon", Components: []string{"part_1-c01", "part_1-c02"}}},
	}
	for range 2 {
		res, err := s.Load(reqctx.New(context.Background(), "r", nil, nil), md)
		if err != nil {
			t.Fatal(err)
		}
		if res != (model.MasterLoadResult{Customers: 2, Parts: 1, Components: 2}) {
			t.Fatalf("result = %+v", res)
		}
	}
	var parts, children, customers int
	_ = db.Pool.QueryRow(context.Background(), `SELECT count(*), count(parent_part_id) FROM part`).Scan(&parts, &children) // checked below
	_ = db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM customer`).Scan(&customers)                           // checked below
	if parts != 3 || children != 2 || customers != 2 {
		t.Fatalf("parts=%d children=%d customers=%d", parts, children, customers)
	}
}
