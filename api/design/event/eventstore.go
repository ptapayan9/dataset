package event

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ptapayan9/dataset/model"
)

// dbLoadRegistry runs at start-up, before any request exists, so it uses the pool.
func dbLoadRegistry(ctx context.Context, pool *pgxpool.Pool) (map[model.EventType]string, error) {
	rows, err := pool.Query(ctx, `SELECT name, id FROM event`)
	if err != nil {
		return nil, fmt.Errorf("event: load registry: %w", err)
	}
	ids := map[model.EventType]string{}
	defer rows.Close()
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			return nil, fmt.Errorf("event: load registry: %w", err)
		}
		ids[model.EventType(name)] = id
	}
	return ids, rows.Err()
}
