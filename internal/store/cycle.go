package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/internal/plc"
	"github.com/ptapayan9/dataset/lib/reqctx"
)

// upsertCycle delegates to the cycle service (bridge until ingest moves, MES-2).
func (s *Store) upsertCycle(ctx context.Context, tx pgx.Tx, orderID string, parentPartID *string, e plc.Event, createdBy string) ([]plc.Fault, error) {
	return s.cycles.Record(reqctx.New(ctx, "", nil, nil).WithTx(tx), orderID, parentPartID, e, createdBy)
}
