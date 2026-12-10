# PLC Cycle Ingest Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Mock PLCs post events concurrently over HTTP to a Go service that parses them into Postgres, pairs `cycle_start`/`cycle_completed` per component, marks cycles passed/failed against 5–15 min, and shows that on a React/TS page.

**Architecture:** One Go module. `internal/plc` is pure parsing/rules (no I/O). `internal/store` owns Postgres (pgx pool, embedded SQL migrations, one transaction per line with a row lock on the order). `internal/api` is the HTTP layer (ingest + read endpoints). `cmd/server` wires it, `cmd/gendata` builds the v2 dummy dataset, `cmd/plcsim` (built separately, see Task 0) is the mock PLC. `web/` is a Vite React app polling the read API.

**Tech Stack:** Go (current stable), stdlib `net/http` + `log/slog`, `github.com/jackc/pgx/v5`, `github.com/rs/xid`; Postgres 16 via docker compose; Node LTS, Vite, React, TypeScript, Vitest.

**Spec:** `docs/superpowers/specs/2026-12-10-plc-cycle-ingest-design.md` (approved 2026-12-10)

**Ticket / branch:** MES-1 / worktree + branch `MES-1-plc-cycle-ingest` at `.claude/worktrees/MES-1-plc-cycle-ingest`

## Global Constraints

- Module path `github.com/ptapayan9/dataset`. Deps limited to pgx/v5, rs/xid (+ Vite/React/Vitest in `web/`). No ORM, no router lib, no CLI lib.
- Parameterised queries only. Plain SQL migrations embedded with `embed`, applied at server startup.
- Config from env, dev defaults match compose, so `docker compose up -d && go run ./cmd/server` works with no extra setup:
  `MES_HTTP_ADDR=:8080`, `MES_DATABASE_URL=postgres://mes:mes@localhost:5432/mes?sslmode=disable`, `MES_DB_MAX_CONNS=20`, `MES_MAX_BODY_BYTES=10485760`, `MES_CYCLE_MIN=5m`, `MES_CYCLE_MAX=15m`.
- Integration tests read `MES_TEST_DATABASE_URL` (default `postgres://mes:mes@localhost:5432/mes_test?sslmode=disable`, DB created by compose init script) and `t.Skip` when unreachable. Each test truncates tables first.
- Event registry = exactly these 15 names: `job_created, tool_ready, job_started, cycle_start, cycle_completed, inspection_passed, inspection_failed, job_blocked, job_unblocked, job_hold, job_completed, shift_handoff, maintenance_ping, sensor_glitch, material_lot_scan`.
- Machine-expected types (null `machine_id` → `"unknown"` + soft fault): `tool_ready, job_started, cycle_start, cycle_completed, inspection_passed, inspection_failed, job_blocked, job_unblocked, sensor_glitch, material_lot_scan`.
- Error codes (one `internal/plc/errors.go`): hard `MES-PLC-001 malformed_json`, `-002 missing_field`, `-003 invalid_type`, `-004 negative_quantity`, `-005 invalid_timestamp`, `-006 unknown_event_type`, `-008 duplicate_conflict`; soft `MES-PLC-101 machine_id_missing`, `-102 part_mismatch`, `-103 customer_mismatch`, `-104 cycle_time_mismatch`; request `MES-REQ-001 body_too_large` (413), `MES-REQ-002 unsupported_content_type` (415); `MES-DB-001 unavailable` (503).
- Logs: slog JSON, constant snake_case event names, `request_id` on every line, never log actor email.
- Commits start with `MES-1: `. No Co-Authored-By or Claude credit lines.

## Review Focus

1. **Two PLC lanes race on one job** (`job_created` and a `cycle_completed` for the same new job in parallel) → one order row, no unique-violation 500, no deadlock; `job_created` fills the placeholder. Test: Task 3 `TestIngestConcurrentSameJob`.
2. **First sight of the same customer/part/component from many requests at once** → exactly one row each. Test: Task 3 `TestIngestConcurrentSameJob` (also asserts row counts), Task 4 `TestComponentConcurrentFirstSight`.
3. **NDJSON with blank lines, CRLF and a trailing newline** → blank lines skipped, `rejected[].line` matches the 1-based line in the body. Test: Task 5 `TestIngestLineNumbers`.
4. **Timestamps with offsets / fractional seconds** (`2026-07-03T13:41:56.250+02:00`) → accepted, stored as UTC instant. Test: Task 1 case `offset_timestamp`.
5. **Body over the cap** → 413 `MES-REQ-001` and *nothing* written (body is fully read under `http.MaxBytesReader` before any line is processed). Test: Task 5 `TestIngestBodyTooLarge`.

---

### Task 0: Repo baseline and worktree

Wait until the separate mock-PLC task (`cmd/plcsim`, `go.mod`) reports done; it is being built in the main folder.

**Files:**
- Create: `.gitignore` (`.claude/worktrees/`, `data/`, `web/node_modules/`, `web/dist/`, `*.out`)

- [ ] **Step 1:** `git init -b main` in `/Users/ptapayan/git/dataset`; confirm `infra/.gitignore` already excludes `.terraform/` and tfstate.
- [ ] **Step 2:** `go vet ./... && go test -race ./cmd/plcsim/...` → PASS (baseline is green).
- [ ] **Step 3:** Commit baseline: `git add -A && git commit -m "MES-1: baseline data, specs, infra, mock PLC"`. Check `git show --stat HEAD` contains no tfstate/`.terraform`.
- [ ] **Step 4:** `git worktree add .claude/worktrees/MES-1-plc-cycle-ingest -b MES-1-plc-cycle-ingest`. All later tasks run there.

### Task 1: PLC event parsing and rules (`internal/plc`)

**Files:**
- Create: `internal/plc/event.go`, `internal/plc/rules.go`, `internal/plc/errors.go`
- Test: `internal/plc/event_test.go`, `internal/plc/rules_test.go`

**Interfaces:**
- Produces:
  - `type EventType string`; `type Registry map[EventType]struct{}`; `func DefaultTypes() []EventType` (the 15, for seeding)
  - `type Event struct { XID string; Timestamp time.Time; State, ActorID string; Type EventType; JobID, PartID, CustomerID, Material string; Customer Customer; MachineID string; Quantity float64; TargetDueAt *time.Time; TargetQuantity *float64; UnitPriceEstimate *float64; CycleID, ComponentID string; CycleTimeSeconds *float64; Metadata map[string]any; Raw []byte; Hash string }` — `Customer{Priority, Facility string}`; `UnitPriceEstimate` read from `metadata.unit_price_estimate`; `Hash` = hex sha256 of `json.Compact(raw)`; `Timestamp` normalised to UTC.
  - `func Parse(line []byte, reg Registry) (Event, []Fault, error)` — hard fault → `*Error`; soft faults returned (only `machine_id_missing` here; others are found by the store).
  - `type Code string` + constants above; `type Fault struct { Code Code; Detail string }`; `type Error struct { Code Code; Field string; Err error }` with `Error()`/`Unwrap()`.
  - `type OrderState string` (`WIP`, `COMPLETED`, `SCRAP`, `HOLD_NC`); `func NextState(e Event) (OrderState, bool)` per spec §4 table (`SCRAP` when `metadata.good_quantity == 0`).
  - `type CycleStatus string` (`open`, `missing_start`, `passed`, `failed`); `type Window struct{ Min, Max time.Duration }`; `func EvaluateCycle(start, end *time.Time, w Window) (CycleStatus, deviationSeconds int)`.

- [ ] **Step 1: Failing table test `TestParse`** with cases (name → expectation):
  `valid_cycle_start` → no error, `CycleID`/`ComponentID` set; `malformed` (`{"xid":`) → `CodeMalformedJSON`; `missing_xid` → `CodeMissingField`, `Field=="xid"`; `missing_job_id` → same with `job_id`; `quantity_string` (`"quantity":"7"`) → `CodeInvalidType`; `negative_quantity` → `CodeNegativeQuantity`; `bad_timestamp` (`"2026-13-01"`) → `CodeInvalidTimestamp`; `unknown_type` (`"cycle_paused"`) → `CodeUnknownEventType`; `cycle_without_cycle_id` → `CodeMissingField` `metadata.cycle_id`; `cycle_without_component` → `metadata.component_id`; `decimal_quantity` (`12.5`) → `Quantity==12.5`; `offset_timestamp` (`2026-07-03T13:41:56.250+02:00`) → `Timestamp.Equal(2026-07-03T11:41:56.25Z)` and `Location()==time.UTC`; `null_machine_on_machine_type` → `MachineID=="unknown"`, faults `[{CodeMachineIDMissing,…}]`; `null_machine_on_job_created` → `MachineID==""`, no faults; `same_bytes_same_hash` / whitespace-only difference → equal `Hash`. Assert codes with `errors.As`.
- [ ] **Step 2:** `go test ./internal/plc/ -run TestParse` → FAIL (undefined).
- [ ] **Step 3:** Implement `event.go` + `errors.go`. Decode into a raw struct with `json.Decoder` (`UseNumber` not needed); distinguish `*json.SyntaxError` → malformed vs `*json.UnmarshalTypeError` → invalid_type (set `Field` from the error).
- [ ] **Step 4: Failing tests `TestNextState`** (one row per spec §4 table line, incl. `job_completed` good 0 → `SCRAP`, `cycle_completed` → `ok==false`) and **`TestEvaluateCycle`** with `Window{5m,15m}`: start only → `open,0`; end only → `missing_start,0`; 300 s → `passed,0`; 900 s → `passed,0`; 299 s → `failed,1`; 1694 s → `failed,794`.
- [ ] **Step 5:** Implement `rules.go`; `go test -race ./internal/plc/` → PASS.
- [ ] **Step 6:** Commit `MES-1: parse and validate PLC events`.

### Task 2: Schema, migrations, compose (`internal/store` bootstrap)

**Files:**
- Create: `docker-compose.yml`, `scripts/init-test-db.sql`, `internal/store/store.go`, `internal/store/migrations/001_init.sql`
- Test: `internal/store/store_test.go`, `internal/store/testdb_test.go` (helper `newTestStore(t) *Store` that skips if DB unreachable and truncates all tables except `event`)

**Interfaces:**
- Consumes: `plc.DefaultTypes()`.
- Produces: `type Store struct` (holds `*pgxpool.Pool`, `plc.Window`); `func Open(ctx context.Context, dsn string, maxConns int32, w plc.Window) (*Store, error)` (opens, pings, migrates, seeds); `func (s *Store) Close()`; `func (s *Store) Ping(ctx) error`; `func (s *Store) Registry(ctx) (plc.Registry, error)`.

Schema per spec §4: tables `actor, event, part (parent_part_id FK part), customer, manufacturing_order (state text NULL, last_event FK event NULL, last_event_at timestamptz NULL, metadata jsonb), manufacturing_order_event (source_id UNIQUE, payload jsonb, payload_hash text), cycle (cycle_id UNIQUE, component_part_id FK part, status text, deviation_seconds int, failure jsonb), ingest_fault`, plus `schema_migrations(version)`. Unique `source_id` on actor/part/customer/manufacturing_order. Indexes: `cycle(status, machine_id)`, `cycle(order_id)`, `manufacturing_order_event(order_id, occurred_at)`. IDs `text` (XID). Compose: `postgres:16`, user/pass/db `mes`, port 5432, volume, init script creating `mes_test`, healthcheck `pg_isready`.

- [ ] **Step 1: Failing `TestOpenMigratesAndSeeds`:** `Open` twice on the test DB (idempotent, no error); `Registry` has exactly 15 entries equal to `plc.DefaultTypes()`; actor `admin` exists once.
- [ ] **Step 2:** `docker compose up -d && go test ./internal/store/ -run TestOpen` → FAIL.
- [ ] **Step 3:** Implement `Open`/migrate (apply each embedded file not in `schema_migrations`, in one tx) and seeds (`ON CONFLICT DO NOTHING`).
- [ ] **Step 4:** Test → PASS.
- [ ] **Step 5:** Commit `MES-1: postgres schema, migrations and compose`.

### Task 3: Ingest a line — orders, history, state, dedupe

**Files:**
- Create: `internal/store/ingest.go`
- Test: `internal/store/ingest_test.go`

**Interfaces:**
- Consumes: `plc.Event`, `plc.Fault`, `plc.NextState`, Task 2 `Store`.
- Produces:
  - `type Outcome string` (`accepted`, `duplicate`); `type LineResult struct { Outcome Outcome; Faults []plc.Fault }`
  - `func (s *Store) IngestLine(ctx context.Context, requestID string, e plc.Event, faults []plc.Fault) (LineResult, error)` — returns `*plc.Error{Code: CodeDuplicateConflict}` for same xid / different hash; writes an `ingest_fault` row for every soft fault (returned and found) and for the conflict.
  - `func (s *Store) RecordRejected(ctx context.Context, requestID, sourceID string, code plc.Code, detail string, raw []byte) error` (raw stored as jsonb if valid JSON, else as `{"raw": "<string>"}`).

Transaction per line, in this order: find-or-create customer, part, actor (`INSERT … ON CONFLICT (source_id) DO NOTHING` then `SELECT id`); `INSERT order ON CONFLICT (source_id) DO NOTHING` then `SELECT … FOR UPDATE`; dedupe check on `manufacturing_order_event.source_id` (insert `ON CONFLICT DO NOTHING`; if 0 rows, compare stored `payload_hash`); on `job_created` fill target fields/metadata/customer/part on the order; part/customer mismatch vs the order's → soft fault; apply `NextState` only if `last_event_at IS NULL OR occurred_at >= last_event_at` (informational types still never change state).

- [ ] **Step 1: Failing tests:**
  - `TestIngestJobCreated` → order `state=WIP`, targets set, one history row.
  - `TestIngestOrphanThenJobCreated` → `tool_ready`@T2 first: order exists, `state=WIP`, targets NULL; then `job_created`@T1: targets/customer metadata set, `state` still `WIP`, `last_event` still `tool_ready`.
  - `TestIngestLateEventDoesNotMoveState` → `job_completed`@T2 then `job_blocked`@T1 → state `COMPLETED`, 2 history rows.
  - `TestIngestDuplicate` → same bytes twice → second `Outcome==duplicate`, 1 history row; different quantity same xid → `errors.As` `CodeDuplicateConflict`, `ingest_fault` row with that code.
  - `TestIngestPartMismatch` → event with other part_id than order → `Faults` contains `CodePartMismatch`.
  - `TestIngestConcurrentSameJob` → 50 goroutines, each a distinct xid for `job_9999` / new `cust_x` / new `part_x` with mixed types and timestamps, one being `job_created` → no errors, exactly 1 order/customer/part row, 50 history rows, `last_event_at` = max timestamp.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement `ingest.go` per the order above. Wrap DB errors `fmt.Errorf("ingest %s: %w", e.XID, err)`.
- [ ] **Step 4:** `go test -race ./internal/store/` → PASS.
- [ ] **Step 5:** Commit `MES-1: ingest PLC lines into orders with row locking and dedupe`.

### Task 4: Cycles and components

**Files:**
- Modify: `internal/store/ingest.go` (call `upsertCycle` inside the same tx for `cycle_start`/`cycle_completed`)
- Create: `internal/store/cycle.go`
- Test: `internal/store/cycle_test.go`

**Interfaces:**
- Consumes: `plc.EvaluateCycle`, `Store.window`.
- Produces: `func (s *Store) upsertCycle(ctx context.Context, tx pgx.Tx, orderID, orderPartID string, e plc.Event) ([]plc.Fault, error)` — find-or-create component `part` (source_id = `ComponentID`, `parent_part_id` = order's part, material from event); `INSERT … ON CONFLICT (cycle_id) DO UPDATE` setting `started_at` or `completed_at`, then `SELECT … FOR UPDATE` and recompute `status`, `deviation_seconds`, `duration_seconds`; `failure` and `quantity` from the completion; `cycle_time_mismatch` when |duration − `cycle_time_seconds`| > 1 s.

- [ ] **Step 1: Failing tests:** `TestCycleStartThenComplete` (12 min → `passed`, deviation 0, duration 720); `TestCycleCompleteThenStart` (28m14s, completion first → `missing_start` after first line, `failed`, deviation 794 after second); `TestCycleTimeMismatch` (timestamps 600 s apart, `cycle_time_seconds` 610 → fault `CodeCycleTimeMismatch`, status from timestamps); `TestComponentIsChildPart` (component row `parent_part_id` = order part id); `TestComponentConcurrentFirstSight` (20 goroutines, different cycles, same new component → 1 part row).
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement `cycle.go`, hook into `IngestLine`.
- [ ] **Step 4:** `go test -race ./internal/store/` → PASS.
- [ ] **Step 5:** Commit `MES-1: pair cycles per component and evaluate 5-15 min window`.

### Task 5: HTTP ingest endpoint and server

**Files:**
- Create: `internal/api/api.go` (routes, middleware), `internal/api/ingest.go`, `internal/api/respond.go` (code → status map, JSON helpers), `cmd/server/main.go`, `cmd/server/config.go`
- Test: `internal/api/ingest_test.go`, `cmd/server/config_test.go`

**Interfaces:**
- Consumes: `plc.Parse`, `Store.IngestLine`, `Store.RecordRejected`, `Store.Registry`, `Store.Ping`.
- Produces: `type Ingester interface { IngestLine(...); RecordRejected(...); Ping(ctx) error }` (defined in `api`, store satisfies it; read methods added in Task 6); `func New(st Ingester, reg plc.Registry, log *slog.Logger, maxBody int64) http.Handler`; `type IngestResponse struct { RequestID string \`json:"request_id"\`; Accepted, Duplicates, SoftFaults int; Rejected []RejectedLine }`, `RejectedLine{Line int; XID string; Code plc.Code}`.

Middleware: request id = valid XID from `X-Request-ID` else `xid.New()`, echoed in header, stored in context, logger with `request_id`; log `request_completed` with `method, route, status, duration_ms, size_bytes, response_bytes`. Ingest: check content type (`application/json` → whole body is one line; `application/x-ndjson` → split on `\n`, trim `\r`, skip blank); read full body under `MaxBytesReader` first; per line `Parse` → hard error → `RecordRejected` + rejected entry; else `IngestLine`; `CodeDuplicateConflict` → rejected entry; any other store error → 503 `MES-DB-001` (already-committed lines stay; replay is safe via dedupe). `/healthz` 200, `/readyz` → `Ping`.

- [ ] **Step 1: Failing tests** with a fake `Ingester`: `TestIngestNDJSONSummary` (lines: good A, good B, A again (fake returns `duplicate`), malformed, good C → `accepted 3, duplicates 1, rejected [{line:4, code:MES-PLC-001}]`); `TestIngestLineNumbers` (body `"\n{good}\r\n\n{bad}\n"` → rejected line 4); `TestIngestBodyTooLarge` (maxBody 100, 200-byte body → 413 `MES-REQ-001`, fake saw 0 calls); `TestIngestUnsupportedContentType` (`text/plain` → 415); `TestIngestDBDown` (fake returns plain error → 503 `MES-DB-001`, body has `request_id`); `TestRequestIDEchoed` (valid XID in header echoed; garbage replaced by a valid XID). `TestLoadConfigDefaults` + invalid `MES_CYCLE_MIN` → error.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement `api` + `cmd/server` (load config → `store.Open` → `Registry` → `api.New` → `http.Server` with read/write timeouts, graceful shutdown on SIGINT/SIGTERM).
- [ ] **Step 4:** `go test -race ./internal/api/ ./cmd/server/` → PASS; manual: `docker compose up -d && go run ./cmd/server` then `go run ./cmd/plcsim cycle -job job_1 -part part_1 -machine press_01 -component part_1-c01 -duration 12m` → response `accepted: 2` (adjust to plcsim's actual flags).
- [ ] **Step 5:** Commit `MES-1: HTTP ingest endpoint and server`.

### Task 6: Read API

**Files:**
- Create: `internal/store/query.go`, `internal/api/read.go`
- Test: `internal/store/query_test.go`, `internal/api/read_test.go`

**Interfaces:**
- Produces (store): `CycleSummary(ctx) (Summary, error)` — `Summary{Total, Passed, Failed, Open, MissingStart int; PassRate float64; Machines []MachineSummary}`, `MachineSummary{MachineID string; Passed, Failed, Open, MissingStart int; AvgSeconds, P95Seconds float64}`; `ListCycles(ctx, CycleFilter) (CyclePage, error)` — `CycleFilter{Status, MachineID, JobID, ComponentID, Cursor string; Limit int}` (limit default 50, max 500; keyset cursor on `cycle.id`), `CyclePage{Cycles []Cycle; NextCursor string}`, `Cycle{CycleID, JobID, ComponentID, MachineID, Status string; StartedAt, CompletedAt *time.Time; DurationSeconds, DeviationSeconds *int; Quantity *float64; Failure json.RawMessage}`; `GetOrder(ctx, jobID) (OrderView, error)` (order + state + events ordered by `occurred_at` + cycles grouped by component with passed/failed counts; `ErrNotFound` in `internal/store/errors.go`); `FaultSummary(ctx) ([]FaultCount, error)` — `FaultCount{Code plc.Code; Count int}`.
- Produces (api): `GET /v1/cycles/summary`, `GET /v1/cycles`, `GET /v1/orders/{job_id}` (404 on `ErrNotFound`), `GET /v1/faults/summary`; `Ingester` interface extended with these four methods.

- [ ] **Step 1: Failing store tests** seeding via `IngestLine`: 2 passed + 1 failed on `press_01`, 1 open on `press_02` → summary totals and per-machine counts, `PassRate≈0.667` (passed/(passed+failed)); `ListCycles{Status:"failed"}` returns 1 with failure JSON; `Limit:1` paging returns cursor then the rest; `GetOrder` unknown → `errors.Is(err, ErrNotFound)`; `GetOrder` known → components grouped. API tests with fake: invalid `limit=abc` → 400; unknown job → 404.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement (`percentile_cont(0.95)` for p95).
- [ ] **Step 4:** `go test -race ./...` → PASS.
- [ ] **Step 5:** Commit `MES-1: read API for cycles, orders and faults`.

### Task 7: Dummy dataset generator (`cmd/gendata`)

**Files:**
- Create: `cmd/gendata/main.go` (flags `-in manufacturing_events.jsonl`, `-out data/plc_events_v2.jsonl`, `-expected data/plc_events_v2.expected.json`, `-seed 42`), `cmd/gendata/gen.go`
- Test: `cmd/gendata/gen_test.go`, `cmd/gendata/testdata/small.jsonl`

**Interfaces:**
- Consumes: `plc.NextState`, `plc.EvaluateCycle`, `plc.Window{5m,15m}`.
- Produces: `func Generate(in io.Reader, out io.Writer, seed int64) (Expected, error)`; `type Expected struct { Lines, Cycles, Passed, Failed int; MaxDriftSeconds map[string]int }` written as JSON.

Rules (spec §7): reshape to §5 shape; `cycle_id = "cyc_" + xid`; component = `part_id + "-c" + two-digit (fnv(xid) % n + 1)` where `n = 3 + fnv(part_id) % 4`; start xid `xid + "_s"`. Lay out per machine: dedupe by xid first (first wins), sort by original completion time, `start = max(completed − cycle_time, prevEnd)`, `end = start + cycle_time`; repeated lines reuse the computed times so exact duplicates stay byte-identical. Failed cycles get `metadata.failure = {reason_code, breakdown_seconds:{setup, material_wait, tool_change, cure, operator_wait}}`, integers summing to `cycle_time_seconds`, largest bucket = `reason_code` (`<bucket>_overrun`), from `rand.New(rand.NewSource(seed ^ fnv(xid)))`. `state` = order state after applying events of that job in timestamp order. Output sorted by timestamp, stable. `Expected` counts after dedupe (keep first in file order).

- [ ] **Step 1: Failing tests** on `small.jsonl` (hand-written: 1 job, 2 machines, 4 cycles incl. one overlapping pair, one exact-duplicate line, one conflict pair, one 1694 s cycle): every `cycle_completed` preceded by a `cycle_start` with same `cycle_id`/`component_id`; no two cycles on one machine overlap; durations unchanged; exact-duplicate pair still byte-identical (both completion and `_s` start); conflict pair shares xid, differs; failure breakdown sums to 1694 and only on failed cycles; running twice with same seed → identical bytes; `job_created` line has `customer.priority`, top-level `target_due_at`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./cmd/gendata/` → PASS; `go run ./cmd/gendata` on the real file → expected JSON shows `cycles 12949, passed 3142, failed 9807`. If not, stop and investigate before continuing.
- [ ] **Step 5:** Commit `MES-1: generate v2 dummy dataset with cycle starts and failure breakdowns`.

### Task 8: Cycle observability page (`web/`)

**Files:**
- Create: `web/` via `npm create vite@latest web -- --template react-ts`; `web/vite.config.ts` (proxy `/v1` → `http://localhost:8080`, vitest config); `web/src/api.ts` (types mirroring Task 6 JSON + fetchers); `web/src/format.ts`; `web/src/usePolling.ts`; `web/src/App.tsx`; `web/src/components/{SummaryTiles,MachineTable,FailedCycles,BreakdownBar,FaultSummary}.tsx`
- Test: `web/src/format.test.ts`

**Interfaces:**
- Consumes: Task 6 endpoints.
- Produces: `formatDuration(seconds: number): string` (`1694 → "28m14s"`, `720 → "12m00s"`), `formatDeviation(seconds: number): string` (`794 → "+13m14s"`, `0 → "—"`), `breakdownSegments(b: Record<string, number>): {key: string; pct: number}[]` (sorted desc, pct sums to 100).

Layout per spec §10 mock. Poll every 5 s (`usePolling(fn, 5000)`); failed list filters by machine and job, "load more" via cursor; breakdown bar coloured per bucket; show "service unreachable" banner on fetch error instead of blank page.

- [ ] **Step 1: Failing `format.test.ts`** with the values above.
- [ ] **Step 2:** `cd web && npx vitest run` → FAIL.
- [ ] **Step 3:** Implement helpers, components, App.
- [ ] **Step 4:** `npx vitest run && npm run build` → PASS (typecheck clean).
- [ ] **Step 5:** Commit `MES-1: cycle observability page`.

### Task 9: End-to-end run and README

**Files:**
- Create: `scripts/e2e.sh`, `README.md`

- [ ] **Step 1:** `scripts/e2e.sh`: `docker compose up -d --wait`; drop/recreate `mes` tables (`TRUNCATE`); `go run ./cmd/gendata`; start `go run ./cmd/server` in background; wait for `/readyz`; `go run ./cmd/plcsim replay -file data/plc_events_v2.jsonl` (lanes = all machines); `curl /v1/cycles/summary` and compare `total/passed/failed` with `data/plc_events_v2.expected.json` via `jq`; exit non-zero on mismatch; kill server.
- [ ] **Step 2:** Run `scripts/e2e.sh` → prints `e2e ok: 12949 cycles, 3142 passed, 9807 failed`, and plcsim summary shows rejected = 5 (`duplicate_conflict`) and duplicates ≥ 14 exact (plus their `_s` starts).
- [ ] **Step 3:** Run again without truncating → all lines `duplicate`, totals unchanged (idempotent replay).
- [ ] **Step 4:** README: prerequisites, `docker compose up -d`, `go run ./cmd/server`, `go run ./cmd/gendata`, plcsim examples, `cd web && npm i && npm run dev`, env vars table, `scripts/e2e.sh`.
- [ ] **Step 5:** `gofmt -l . ` empty, `go vet ./...`, `go test -race ./...`, `cd web && npx vitest run && npm run build` → all PASS. Commit `MES-1: end-to-end script and README`.
