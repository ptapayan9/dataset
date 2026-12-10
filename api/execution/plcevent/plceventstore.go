package plcevent

import (
	"github.com/jackc/pgx/v5"

	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/reqctx"
)

// dbInLineTx runs fn in one READ COMMITTED transaction for a single line,
// passing a line-scoped context so every service's store call shares it.
// plcevent owns no tables; this is its only data access.
func dbInLineTx(rc *reqctx.Context, db *datastore.DB, fn func(lrc *reqctx.Context) error) error {
	return db.InTx(rc, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		return fn(rc.WithTx(tx))
	})
}
