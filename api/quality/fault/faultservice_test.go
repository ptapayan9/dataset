package fault_test

import (
	"context"
	"strings"
	"testing"

	"github.com/ptapayan9/dataset/api/quality/fault"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/testdb"
)

func rc() *reqctx.Context { return reqctx.New(context.Background(), "req_1", nil, nil) }

func count(t *testing.T, db *datastore.DB, sql string) int {
	t.Helper()
	var n int
	if err := db.Pool.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestRecordRejected(t *testing.T) {
	db := testdb.New(t, "fault")
	s := fault.NewService(db)
	if err := s.Record(rc(), "req_1", "evt_9", errorhandler.CodeMalformedJSON, "bad", []byte(`{"xid":`)); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(rc(), "req_1", "", errorhandler.CodeUnknownEventType, "cycle_paused", []byte(`{"xid":"e"}`)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM ingest_fault WHERE request_id = 'req_1'`); n != 2 {
		t.Fatalf("rows = %d", n)
	}
	if n := count(t, db, `SELECT count(*) FROM ingest_fault WHERE payload->>'raw' = '{"xid":'`); n != 1 {
		t.Fatal("malformed payload not kept as raw string")
	}
}

// Postgres rejects NUL and invalid UTF-8 in text/jsonb; a rejected line must
// still be recordable or the whole batch fails with 503 on every retry.
func TestRecordUnstorableInput(t *testing.T) {
	db := testdb.New(t, "fault")
	s := fault.NewService(db)
	inputs := map[string][]byte{
		"nul_escape":   []byte(`{"xid":"e1","note":"a\u0000b"}`),
		"invalid_utf8": []byte("{\"xid\":\"e2\",\"note\":\"\xff\"}"),
	}
	for name, raw := range inputs {
		if err := s.Record(rc(), "req", "evt_\x00"+strings.Repeat("x", 5000), errorhandler.CodeMalformedJSON, "bad \x00 detail", raw); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM ingest_fault WHERE request_id = 'req'`); n != len(inputs) {
		t.Fatalf("rows = %d", n)
	}
}

func TestFaultSummary(t *testing.T) {
	db := testdb.New(t, "fault")
	s := fault.NewService(db)
	for _, src := range []string{"e1", "e2"} {
		if err := s.Record(rc(), "req", src, errorhandler.CodeMachineIDMissing, "no machine", nil); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Summary(rc())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Code != errorhandler.CodeMachineIDMissing || got[0].Count != 2 {
		t.Fatalf("summary = %+v", got)
	}
}
