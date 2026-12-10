package part

import (
	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/lib/reqctx"
)

func dbFindOrCreate(rc *reqctx.Context, sourceID, material string, parentID *string, createdBy string) (string, error) {
	if _, err := rc.Tx().Exec(rc, `
		INSERT INTO part (id, source_id, partnumber, material, parent_part_id, created_by)
		VALUES ($1, $2, $2, NULLIF($3, ''), $4, $5) ON CONFLICT (source_id) DO NOTHING`,
		xid.New().String(), sourceID, material, parentID, createdBy); err != nil {
		return "", err
	}
	var id string
	err := rc.Tx().QueryRow(rc, `SELECT id FROM part WHERE source_id = $1`, sourceID).Scan(&id)
	return id, err
}
