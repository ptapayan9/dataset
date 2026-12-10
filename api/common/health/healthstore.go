package health

import (
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/reqctx"
)

func dbPing(rc *reqctx.Context, db *datastore.DB) error { return db.Ping(rc) }
