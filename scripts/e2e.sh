#!/usr/bin/env bash
# End-to-end check: generate the v2 dataset, replay it as concurrent PLCs into a
# fresh database, and compare what the service stored with what the generator
# says it should have. Then replay again to prove ingest is idempotent.
set -euo pipefail

cd "$(dirname "$0")/.."
BASE_URL="${MES_URL:-http://localhost:8080}"
DATA=data/plc_events_v2.jsonl
EXPECTED=data/plc_events_v2.expected.json
BIN="$(mktemp -d)"
SERVER_PID=""

cleanup() {
  [[ -n "$SERVER_PID" ]] && kill "$SERVER_PID" 2>/dev/null || true
  rm -rf "$BIN"
}
trap cleanup EXIT

fail() { echo "e2e FAILED: $*" >&2; exit 1; }

# field <summary-file> <label> — reads one number from plcsim's replay summary.
field() { awk -F': *' -v k="$2" '$1 == k { print $2 }' "$1"; }

echo "==> postgres"
docker compose up -d --wait >/dev/null

echo "==> build"
go build -o "$BIN/server" ./cmd/server
go build -o "$BIN/plcsim" ./cmd/plcsim
go run ./cmd/gendata >/dev/null 2>&1 || fail "gendata"

echo "==> server"
if curl -s -o /dev/null "$BASE_URL/healthz"; then
  fail "something is already listening on $BASE_URL; stop it first"
fi
"$BIN/server" >"$BIN/server.log" 2>&1 &
SERVER_PID=$!
for _ in $(seq 1 50); do
  curl -sf "$BASE_URL/readyz" >/dev/null && break
  sleep 0.2
done
curl -sf "$BASE_URL/readyz" >/dev/null || { cat "$BIN/server.log"; fail "server not ready"; }

echo "==> reset tables"
docker compose exec -T postgres psql -q -U mes -d mes -c \
  "TRUNCATE cycle, manufacturing_order_event, ingest_fault, manufacturing_order, part, customer CASCADE; DELETE FROM actor WHERE source_id <> 'admin'" >/dev/null

echo "==> load master data (customers, parts, components)"
"$BIN/plcsim" master -url "$BASE_URL" -file data/master_data.json >/dev/null || fail "master data"

lines=$(jq .lines "$EXPECTED")
dups=$(jq .duplicate_lines "$EXPECTED")
conflicts=$(jq .conflict_lines "$EXPECTED")

check_summary() {
  local sum
  sum=$(curl -sf "$BASE_URL/v1/cycles/summary")
  for k in total:cycles passed:passed failed:failed; do
    local got want
    got=$(jq ".${k%%:*}" <<<"$sum")
    want=$(jq ".${k##*:}" "$EXPECTED")
    [[ "$got" == "$want" ]] || fail "${k%%:*} = $got, want $want"
  done
}

echo "==> replay 1 ($lines lines, concurrent lanes)"
"$BIN/plcsim" replay -url "$BASE_URL" -file "$DATA" 2>"$BIN/replay1.txt" >/dev/null || { cat "$BIN/replay1.txt"; fail "replay 1"; }
cat "$BIN/replay1.txt"
[[ $(field "$BIN/replay1.txt" "http errors") == 0 ]] || fail "http errors on replay 1"
[[ $(field "$BIN/replay1.txt" "accepted") == $((lines - dups - conflicts)) ]] || fail "accepted != lines - duplicates - conflicts"
[[ $(field "$BIN/replay1.txt" "duplicates") == "$dups" ]] || fail "duplicates != $dups"
[[ $(field "$BIN/replay1.txt" "rejected") == "$conflicts" ]] || fail "rejected != $conflicts"
check_summary

echo "==> replay 2 (same file again: everything must be a duplicate)"
"$BIN/plcsim" replay -url "$BASE_URL" -file "$DATA" 2>"$BIN/replay2.txt" >/dev/null || { cat "$BIN/replay2.txt"; fail "replay 2"; }
[[ $(field "$BIN/replay2.txt" "accepted") == 0 ]] || fail "replay 2 accepted new lines"
[[ $(field "$BIN/replay2.txt" "rejected") == "$conflicts" ]] || fail "replay 2 rejected != $conflicts"
check_summary

echo "==> replay deliberate faults (data/plc_faults.jsonl)"
FAULTS_EXPECTED=data/plc_faults.expected.json
before=$(curl -sf "$BASE_URL/v1/faults/summary")
"$BIN/plcsim" replay -url "$BASE_URL" -file data/plc_faults.jsonl 2>"$BIN/faults.txt" >/dev/null || true
after=$(curl -sf "$BASE_URL/v1/faults/summary")
added=$(jq -n --argjson b "$before" --argjson a "$after" -S \
  '[$a[] as $x | {($x.code): ($x.count - ([$b[] | select(.code == $x.code) | .count] | add // 0))}] | add | with_entries(select(.value > 0))')
want=$(jq -S '.rejected + .soft' "$FAULTS_EXPECTED")
[[ "$added" == "$want" ]] || fail "fault codes differ: got $added want $want"
[[ $(field "$BIN/faults.txt" "rejected") == $(jq '[.rejected[]] | add' "$FAULTS_EXPECTED") ]] || fail "fault rejects differ"
echo "faults ok: $(jq -c '.rejected + .soft' "$FAULTS_EXPECTED")"

echo "e2e ok: $(jq -r '"\(.cycles) cycles, \(.passed) passed, \(.failed) failed"' "$EXPECTED")"
