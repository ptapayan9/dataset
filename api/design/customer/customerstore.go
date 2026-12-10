package customer

import (
	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/lib/reqctx"
)

func dbFindOrCreate(rc *reqctx.Context, sourceID, createdBy string) (string, error) {
	if _, err := rc.Tx().Exec(rc, `INSERT INTO customer (id, source_id, name, created_by) VALUES ($1, $2, $2, $3) ON CONFLICT (source_id) DO NOTHING`, xid.New().String(), sourceID, createdBy); err != nil {
		return "", err
	}
	var id string
	err := rc.Tx().QueryRow(rc, `SELECT id FROM customer WHERE source_id = $1`, sourceID).Scan(&id)
	return id, err
}
