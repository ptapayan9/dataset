# MES PLC cycle ingest

Mock PLCs post manufacturing events over HTTP to a Go service. The service parses them into
Postgres, pairs each `cycle_start` with its `cycle_completed` per component, and marks the cycle
**passed** (5–15 min) or **failed**. A React page shows pass/fail per machine and, for failed
cycles, where the time went.

Design: `docs/superpowers/specs/2026-12-10-plc-cycle-ingest-design.md`

## Prerequisites

Docker, Go 1.27+, Node 22+, `jq` (for the e2e script).

## Run it

```sh
docker compose up -d                 # Postgres on :5432 (db mes, plus mes_test for tests)
go run ./cmd/server                  # service on :8080, migrates on start
go run ./cmd/gendata                 # writes data/plc_events_v2.jsonl (+ .expected.json)
go run ./cmd/plcsim replay -file data/plc_events_v2.jsonl   # concurrent PLCs, one lane per machine
cd web && npm install && npm run dev # page on http://localhost:5173
```

One-off events from the mock PLC (see `cmd/plcsim/README.md` for all flags):

```sh
go run ./cmd/plcsim cycle -job job_0080 -part part_1015 -machine press_04 -component part_1015-c02 -duration 22m -qty 7
go run ./cmd/plcsim send -type job_blocked -job job_0080 -machine press_04 -meta '{"reason":"material"}'
go run ./cmd/plcsim send -dry-run -type cycle_start -job job_0080   # print the payload only
```

## API

| Method | Path | |
|---|---|---|
| POST | `/v1/plc/events` | `application/json` (one event) or `application/x-ndjson` (batch). 200 with `{request_id, accepted, duplicates, soft_faults, rejected[]}`, even when some lines are rejected |
| GET | `/v1/cycles/summary` | totals and per-machine pass/fail, avg, p95 |
| GET | `/v1/cycles?status=&machine_id=&job_id=&component_id=&limit=&cursor=` | cycle list |
| GET | `/v1/orders/{job_id}` | order state, history, per-component results |
| GET | `/v1/faults/summary` | ingest fault counts by code |
| GET | `/healthz`, `/readyz` | liveness, DB readiness |

Every response carries `X-Request-ID` (send a valid XID to set it yourself). Error and fault codes
live in `internal/plc/errors.go`: `MES-PLC-0xx` rejected lines, `MES-PLC-1xx` accepted with a
fallback, `MES-REQ-*` / `MES-DB-*` whole-request failures.

## Configuration

| Env | Default |
|---|---|
| `MES_HTTP_ADDR` | `:8080` |
| `MES_DATABASE_URL` | `postgres://mes:mes@localhost:5432/mes?sslmode=disable` |
| `MES_DB_MAX_CONNS` | `20` |
| `MES_MAX_BODY_BYTES` | `10485760` |
| `MES_CYCLE_MIN` / `MES_CYCLE_MAX` | `5m` / `15m` |

## Tests

```sh
MES_REQUIRE_DB=1 go test -race ./...   # DB tests use mes_test; without MES_REQUIRE_DB they skip if Postgres is down
cd web && npx vitest run && npm run build
scripts/e2e.sh                          # full replay twice; asserts totals and idempotency (port 8080 must be free)
```
