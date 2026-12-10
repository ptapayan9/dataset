package fault

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/model"
)

// querier is satisfied by both pgx.Tx and *pgxpool.Pool.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// dbInsertFault stores a fault. Rejected input is evidence, so it is made
// storable rather than refused: Postgres text/jsonb reject NUL and invalid
// UTF-8, and a fault that can't be written would fail the whole batch.
func dbInsertFault(ctx context.Context, q querier, requestID, sourceID string, code errorhandler.Code, detail string, raw []byte) error {
	var payload []byte
	if raw != nil {
		if json.Valid(raw) && utf8.Valid(raw) && !bytes.Contains(raw, []byte(`\u0000`)) {
			payload = raw
		} else {
			wrapped, err := json.Marshal(map[string]string{"raw": storable(strings.ReplaceAll(string(raw), `\u0000`, ""))})
			if err != nil {
				return err
			}
			payload = wrapped
		}
	}
	sourceID = storable(sourceID)
	if len(sourceID) > model.MaxIDLength {
		sourceID = strings.ToValidUTF8(sourceID[:model.MaxIDLength], "")
	}
	_, err := q.Exec(ctx, `INSERT INTO ingest_fault (id, request_id, source_id, code, detail, payload) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6)`,
		xid.New().String(), requestID, sourceID, string(code), storable(detail), payload)
	return err
}

func dbSummary(ctx context.Context, q querier) ([]model.FaultCount, error) {
	rows, err := q.Query(ctx, `SELECT code, count(*) FROM ingest_fault GROUP BY code ORDER BY code`)
	if err != nil {
		return nil, err
	}
	counts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[model.FaultCount])
	if err != nil {
		return nil, err
	}
	if counts == nil {
		counts = []model.FaultCount{}
	}
	return counts, nil
}

// storable strips NUL bytes and replaces invalid UTF-8 so Postgres accepts the text.
func storable(s string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "�")
}
