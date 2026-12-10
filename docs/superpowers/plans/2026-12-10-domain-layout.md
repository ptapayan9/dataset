# Domain-grouped Layout Refactor Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move the MES service from `internal/{api,plc,store}` into a domain-grouped, package-per-entity layout (handler → service → store) with a route registry, goose migrations in a separate `db/` module, Swagger-generated docs and client, and an entity scaffold generator, without changing behaviour.

**Architecture:** Build the shared plumbing first (`db/`, `lib/`, `model/`), then move one entity at a time into `api/<domain>/<entity>/`. The old packages keep working until the server is rewired. Each move carries its existing tests over (adapted to the new signatures), so the suite stays green throughout. Ingest keeps one transaction per line; read routes get one per request.

**Tech Stack:** Go 1.27, pgx/v5 (+ `pgx/v5/stdlib` for goose), `github.com/pressly/goose/v3`, `github.com/swaggo/swag` (annotations + CLI), Postgres 16, Vite/React/TS with `orval` for the generated client.

**Spec:** `docs/superpowers/specs/2026-12-10-domain-layout-design.md` (approved 2026-12-10)

**Ticket / branch:** MES-2 / worktree + branch `MES-2-domain-layout` at `.claude/worktrees/MES-2-domain-layout`

## Global Constraints

- **No behaviour change:**
  - Same endpoints, status codes, JSON bodies (snake_case keys) and `MES-*` codes.
  - The e2e result stays `12949 cycles, 3142 passed, 9807 failed`, with replay 1 `accepted 32449 / duplicates 30 / rejected 5`.
  - `cmd/plcsim` stays untouched.
- **Generic names only** (user decision): `Service`, `NewService`, `MockService`, `route.Wrap`, `reqctx.Context`, and files `xhandler.go`, `xservice.go`, `xstore.go`, `xmock.go`, `xhandler_test.go`, `xservice_test.go`. None of the photo codebase's names.
- Flow `route.Wrap → handler → Service → store`. A store writes only its own tables (ownership in the spec §5); it may read others' via joins. No package calls another package's store.
- Every package has `type Service interface{...}`, an unexported implementation struct, and `NewService(deps...) Service` (returning the interface so `MockService` substitutes cleanly). No package-level mutable state.
- Ingest: one tx per line (`datastore.InTx`). Read routes: one read-only tx per request opened by `route.Wrap`.
- Lock order inside a line: customer → part → actor → order → component part.
- Module `github.com/ptapayan9/dataset`, plus `db/` module `github.com/ptapayan9/dataset/db` via `replace ... => ./db`.
- Gate after every task: `gofmt -l .` empty, `go vet ./...`, `MES_REQUIRE_DB=1 go test -count=1 -race ./...` green.
- Commits are prefixed `MES-2: ` with no Claude credit lines.

## Review Focus

1. **A service uses the request context instead of the line context during ingest.** That would mean nil or wrong tx, and lines no longer isolated. Expected: a bad line still rolls back alone and earlier lines persist. Test: Task 7 `TestIngestBadLineMidBatchKeepsOthers`.
2. **The ingest route accidentally gets a request-wide tx from `route.Wrap`.** Expected: `POST /v1/plc/events` has `Tx: route.TxNone`. Test: Task 8 `TestIngestRouteHasNoRequestTx`.
3. **The JSON shape of the read endpoints drifts.** For example, a struct moved to `model/` loses a json tag, and the page or generated client silently breaks. Expected: identical keys. Test: Task 5 and Task 6 `TestSummaryJSONKeys` / `TestOrderJSONKeys`.
4. **The server starts against an old local DB** that has the MES-1 `schema_migrations` table and no goose table. Expected: a clear startup error telling the user to run `docker compose down -v`, not "relation actor already exists". Test: Task 1 `TestUpRefusesLegacySchema`.
5. **A new api package isn't registered in `routes.go`.** Expected: the registry test fails and names it. Test: Task 8 `TestEveryRoutesPackageRegistered` (also exercised by the scaffold test in Task 10).

---

### Task 0: Worktree and baseline

- [ ] **Step 1:** From `/Users/ptapayan/git/dataset` on up-to-date `main`: `git worktree add .claude/worktrees/MES-2-domain-layout -b MES-2-domain-layout`. Move the untracked spec and this plan into the worktree and commit them as `MES-2: domain layout design and plan`. All later tasks run there.
- [ ] **Step 2:** `MES_REQUIRE_DB=1 go test -count=1 -race ./...` → all 6 packages `ok`.

### Task 1: `db/` module, goose migrations, datastore, per-package test schemas

**Files:**
- Create: `db/go.mod`, `db/migrator.go`, `db/migrations/20261210000000_MES-1-init.sql` (today's `internal/store/migrations/001_init.sql` with `-- +goose Up`), `db/migrations/20261210000100_MES-2-seed-registry.sql` (the 15 event types with ids `'et_' || name`, and `admin` actor with id `'actor_admin'`), `lib/datastore/datastore.go`, `lib/testdb/testdb.go`
- Modify: `go.mod` (`require` + `replace github.com/ptapayan9/dataset/db => ./db`), `internal/store/store.go` (`Open` uses `datastore.Open` + `db.Up`; delete `migrate`, `seed`, embedded migrations), `internal/store/testdb_test.go` (use `lib/testdb`), `scripts/e2e.sh` (`DELETE FROM actor WHERE source_id <> 'admin'` instead of truncating actor; drop the restart)
- Delete: `internal/store/migrations/`
- Test: `db/migrator_test.go`, `lib/testdb/testdb_test.go`

**Interfaces:**
- Produces:
  - `db.Up(ctx context.Context, sqlDB *sql.DB) error`, plus `db.ErrLegacySchema`
  - `datastore.Open(ctx, dsn string, maxConns int32) (*datastore.DB, error)` with `(*DB).Pool *pgxpool.Pool`, `Ping(ctx) error`, `Close()`, `InTx(ctx context.Context, opts pgx.TxOptions, fn func(pgx.Tx) error) error`, `SQL() *sql.DB` (via `stdlib.OpenDBFromPool`)
  - `testdb.New(t *testing.T, schema string) *datastore.DB`: creates the schema in `mes_test`, opens with `search_path=<schema>`, runs `db.Up`, truncates all tables except `event`, deletes non-admin actors, skips or fails per `MES_REQUIRE_DB`

- [ ] **Step 1: Failing tests:**
  - `TestUpIdempotentAndSeeds`: `Up` twice on a fresh schema → no error; `event` has 15 rows equal to the registry names; one `actor` with `source_id='admin'`.
  - `TestUpRefusesLegacySchema`: a schema containing `schema_migrations` and no `goose_db_version` → `errors.Is(err, db.ErrLegacySchema)`, and the message contains `docker compose down -v`.
  - `TestSchemasAreIsolated`: `testdb.New(t,"iso_a")` and `testdb.New(t,"iso_b")`; an insert into `customer` in a → b's count is 0.
- [ ] **Step 2:** `cd db && go test ./...` and `go test ./lib/testdb/` → FAIL (undefined).
- [ ] **Step 3:** Implement. `db.Up`: check legacy first (the `to_regclass('schema_migrations')` and `to_regclass('goose_db_version')` queries), then `goose.SetBaseFS(embedded)`, `goose.SetDialect("postgres")`, `goose.UpContext`.
- [ ] **Step 4:** Gate → green (existing `internal/store` tests now run on schema `store`). `docker compose down -v && docker compose up -d --wait` first if the local DB has the MES-1 table.
- [ ] **Step 5:** Commit `MES-2: db module with goose migrations, datastore and per-package test schemas`.

### Task 2: `lib/` request plumbing and `model/`

**Files:**
- Create: `lib/errorhandler/errorhandler.go` (move `plc.Code` and the constants verbatim; `Error{Code, Field, Err}`; `Status(Code) int` from `internal/api/respond.go:statusFor`), `lib/response/response.go` (`WriteJSON`, `WriteError`, `ErrorBody{RequestID, Code, Message}`), `lib/reqctx/reqctx.go`, `lib/route/route.go`, `model/{event.go,order.go,cycle.go,fault.go,ingest.go}`
- Modify: `internal/plc`, `internal/store`, `internal/api` to import the moved types (the old packages become thin users of `lib/` + `model/`)
- Test: `lib/route/route_test.go`, `lib/errorhandler/errorhandler_test.go`

**Interfaces:**
- Produces:
  - `reqctx.Context struct { context.Context; ID string; Log *slog.Logger; Request *http.Request }` with `Tx() pgx.Tx` and `WithTx(tx pgx.Tx) *Context`, which returns a copy.
  - `route.TxMode` (`TxNone`, `TxRead`); `route.HandlerFunc func(rc *reqctx.Context) (any, error)`; `route.Route{Name, Method, Pattern string; Handler HandlerFunc; SuccessStatus int; Tx TxMode}`; `route.Routes []route.Route`; `route.Mount(mux *http.ServeMux, db *datastore.DB, log *slog.Logger, rs ...route.Routes)`, which applies `Wrap` to each.
  - `Wrap`:
    - Request id from `X-Request-ID` if it's a valid XID, else a new one, echoed in the header.
    - Logger with `request_id`.
    - With `TxRead`, opens a read-only tx and commits it after the handler.
    - Writes `SuccessStatus` + JSON. An error goes through `errorhandler`:
      - `*errorhandler.Error` → `Status(code)`
      - `errorhandler.ErrNotFound` → 404 `MES-REQ-004`
      - anything else → 503 `MES-DB-001`
    - Logs `request_completed` with `method, route, status, duration_ms, size_bytes, response_bytes`.
  - `model.*`: `EventType` + constants, `Registry`, `Customer`, `Event` (from `plc.Event`), `OrderState`, `CycleStatus`, `Window`, `Fault`, `Outcome`, `LineResult`, `LockedOrder{ID string; CustomerID, PartID *string; LastEventAt *time.Time}`, `IngestResponse`, `RejectedLine`, `Summary`, `MachineSummary`, `CycleFilter`, `CyclePage`, `Cycle`, `OrderView`, `OrderEvent`, `ComponentSummary`, `FaultCount`. Same json tags as today; data only.

- [ ] **Step 1: Failing tests:**
  - Move `TestRequestIDEchoed` and `TestRequestLogHasRoute` from `internal/api` to `route_test.go`, against `Wrap`.
  - `TestWrapReadTx`: a handler with `TxRead` sees `rc.Tx() != nil`; with `TxNone` it sees nil.
  - `TestWrapErrorMapping`:
    - `&errorhandler.Error{Code: CodeInvalidQuery}` → 400
    - `fmt.Errorf("x: %w", errorhandler.ErrNotFound)` → 404 `MES-REQ-004`
    - `errors.New("boom")` → 503 `MES-DB-001`
    - each body has a `request_id`
  - `TestStatus` in errorhandler is table-driven over the 5 request codes.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement. Rewire the old packages to the moved types. Delete `internal/plc/errors.go` and `internal/api/respond.go`.
- [ ] **Step 4:** Gate → green.
- [ ] **Step 5:** Commit `MES-2: lib plumbing (reqctx, route, errorhandler, response) and model package`.

### Task 3: `api/design/{event,part,customer,actor}`

**Files:**
- Create, per package: `xservice.go`, `xstore.go`, `xmock.go` and `xservice_test.go`, for `event`, `part`, `customer` and `actor`
- Modify: `internal/store/ingest.go` (find-or-create and the registry come from these services; delete `findOrCreate`, `loadEventIDs`, `Registry`)

**Interfaces:**
- Produces:
  - `event.NewService(ctx context.Context, db *datastore.DB) (event.Service, error)`, which loads the registry once. The interface `event.Service { Registry() model.Registry; ID(t model.EventType) (string, bool) }`.
  - `part.Service { FindOrCreate(rc *reqctx.Context, sourceID, material string, parentID *string, createdBy string) (*string, error) }`
  - `customer.Service { FindOrCreate(rc *reqctx.Context, sourceID, createdBy string) (*string, error) }`
  - `actor.Service { FindOrCreate(rc *reqctx.Context, sourceID, createdBy string) (*string, error) }`
  - Every `FindOrCreate` returns nil for an empty sourceID. Each uses `INSERT … ON CONFLICT (source_id) DO NOTHING` + `SELECT` on `rc.Tx()`, with no row lock.

- [ ] **Step 1: Failing tests:**
  - `TestRegistryHas15Types` (event).
  - `TestFindOrCreateConcurrentFirstSight` for part, customer and actor: 20 goroutines, each in its own `InTx`, the same new sourceID → 1 row, every goroutine gets the same id.
  - `TestComponentHasParent` (part): parentID set → the row's `parent_part_id` equals it.
  - `TestEmptySourceIDReturnsNil`.
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement + rewire `internal/store`. **Step 4:** Gate → green.
- [ ] **Step 5:** Commit `MES-2: design domain services (event registry, part, customer, actor)`.

### Task 4: `api/quality/fault`

**Files:** `api/quality/fault/{faulthandler.go,faultservice.go,faultstore.go,faultmock.go,faulthandler_test.go,faultservice_test.go}`. Modify `internal/store` and `internal/api` to use it, and delete `insertFault`, `storable`, `RecordRejected` and `FaultSummary` from the old packages.

**Interfaces:**
- Produces:
  - `fault.Service { Record(rc *reqctx.Context, requestID, sourceID string, code errorhandler.Code, detail string, raw []byte) error; Summary(rc *reqctx.Context) ([]model.FaultCount, error) }`
  - `fault.NewHandler(s fault.Service)` with `Routes()` → `GET /v1/faults/summary`, `Tx: TxRead`.
  - `Record` writes on `rc.Tx()` when one is present, else on the pool. It keeps today's sanitising: NUL, invalid UTF-8, and sourceID cut to `MaxIDLength`.

- [ ] **Step 1: Failing tests:**
  - Move `TestRecordRejected`, `TestRecordRejectedUnstorableInput` and `TestFaultSummary` from `internal/store` to `faultservice_test.go`.
  - `TestFaultSummaryRoute` (handler with MockService) → 200, body `[{"code":"MES-PLC-101","count":2}]`.
- [ ] **Steps 2–4:** RED → implement → gate green.
- [ ] **Step 5:** Commit `MES-2: quality/fault package`.

### Task 5: `api/quality/cycle`

**Files:** the `cycle{handler,service,store,mock}.go` files plus their tests. Move `EvaluateCycle` (from `internal/plc/rules.go`) and `upsertCycle`, `CycleSummary` and `ListCycles` (from `internal/store`) here.

**Interfaces:**
- Consumes: `part.Service`.
- Produces:
  - `cycle.Evaluate(start, end *time.Time, w model.Window) (model.CycleStatus, int)`, which is pure.
  - `cycle.NewService(parts part.Service, w model.Window)`.
  - `cycle.Service`:
    - `Record(rc, orderID string, parentPartID *string, e model.Event, createdBy string) ([]model.Fault, error)`
    - `Summary(rc) (model.Summary, error)`
    - `List(rc, f model.CycleFilter) (model.CyclePage, error)`
  - `cycle.NewHandler(s)` routes: `GET /v1/cycles/summary`, `GET /v1/cycles`, both `TxRead`. The query validation is unchanged: bad `status` or a `limit` outside 1–500 → 400 `MES-REQ-003`.

- [ ] **Step 1: Failing tests:**
  - Move `TestEvaluateCycle`, all of `internal/store/cycle_test.go` and `TestCycleSummary` / `TestListCycles`, adapted to call `Record` inside `InTx`.
  - Move the read-endpoint cases of `TestReadEndpoints` for cycles to `cyclehandler_test.go`.
  - `TestSummaryJSONKeys`: marshal a `model.Summary` → its keys are exactly `total, passed, failed, open, missing_start, pass_rate, machines`; the machine keys are `machine_id, passed, failed, open, missing_start, avg_seconds, p95_seconds`.
- [ ] **Steps 2–4:** RED → implement → gate green.
- [ ] **Step 5:** Commit `MES-2: quality/cycle package`.

### Task 6: `api/execution/order`

**Files:** the `order{handler,service,store,mock}.go` files plus their tests. Move `NextState`, `lockOrder`, the event insert and duplicate lookup, `mismatchFaults`, `applyOrderChanges`, `orderMetadata` and `GetOrder` here.

**Interfaces:**
- Produces:
  - `order.NextState(e model.Event) (model.OrderState, bool)`, which is pure.
  - `order.Service`:
    - `Lock(rc, jobID string, customerID, partID *string, createdBy string) (model.LockedOrder, error)`
    - `RecordEvent(rc, o model.LockedOrder, eventID string, actorID *string, e model.Event, createdBy string) (inserted bool, storedHash string, err error)`
    - `Apply(rc, o model.LockedOrder, e model.Event, eventID string, customerID, partID *string) ([]model.Fault, error)`
    - `Get(rc, jobID string) (model.OrderView, error)`, which wraps `errorhandler.ErrNotFound`
  - `order.NewHandler(s)` route: `GET /v1/orders/{job_id}`, `TxRead`.

- [ ] **Step 1: Failing tests:**
  - Move `TestNextState` and `TestGetOrder`.
  - Move the order-state cases from `internal/store/ingest_test.go`: JobCreated, OrphanThenJobCreated, LateEventDoesNotMoveState, InformationalEventDoesNotMoveState, PartMismatch. They exercise `Lock`, `RecordEvent` and `Apply` directly inside `InTx`.
  - `TestOrderJSONKeys`: the keys are `job_id, state, last_event, last_event_at, customer_id, part_id, target_due, target_quantity, unit_price_estimate, metadata, events, components`.
  - Handler: an unknown job → 404 `MES-REQ-004`.
- [ ] **Steps 2–4:** RED → implement → gate green.
- [ ] **Step 5:** Commit `MES-2: execution/order package`.

### Task 7: `api/execution/plcevent` and `api/common/health`

**Files:** `plcevent{handler,service,store,mock}.go` plus their tests. Move `plc.Parse` and its helpers to `plceventservice.go`. `plceventstore.go` holds `dbStoredHash(rc, xid)`, the only plcevent-owned read; the other writes go through the injected services. Add `api/common/health/{healthhandler,healthservice,healthstore,healthmock}.go` plus tests. Delete `internal/plc` and `internal/store/ingest.go`.

**Interfaces:**
- Consumes: `event`, `customer`, `part`, `actor`, `order`, `cycle` and `fault` services.
- Produces:
  - `plcevent.NewService(db *datastore.DB, ev event.Service, cu customer.Service, pa part.Service, ac actor.Service, or order.Service, cy cycle.Service, fa fault.Service)`.
  - `plcevent.Service { Ingest(rc *reqctx.Context, body []byte, ndjson bool) (model.IngestResponse, error) }`.
  - `plcevent.Parse(line []byte, reg model.Registry) (model.Event, []model.Fault, error)`.
  - `plcevent.NewHandler(s plcevent.Service, maxBody int64)` route: `POST /v1/plc/events`, `Tx: TxNone`. The handler keeps the content-type check (415), reads the whole body under `MaxBytesReader` (413) before calling `Ingest`, and returns 200 with the response.
  - `health` routes: `GET /healthz`, `GET /readyz` (`Ping` → 503 `MES-DB-001`), both `TxNone`.

Per line inside `Ingest`:

```
db.InTx(rc, ReadCommitted, func(tx) error {
  lrc := rc.WithTx(tx)
  customer → part → actor FindOrCreate(lrc)
  order.Lock(lrc)
  inserted, hash := order.RecordEvent(lrc)
  if !inserted → return errDuplicate{hash}   // rolls back the line
  order.Apply(lrc); if cycle type → cycle.Record(lrc)
  fault.Record(lrc) for each soft fault
})
```

On `errDuplicate`, an identical hash counts as a duplicate. A different hash means `fault.Record(rc, …CodeDuplicateConflict)` and a rejected entry. Any other error returns 503 for the whole request, as today.

- [ ] **Step 1: Failing tests:**
  - Move `TestParse` and `TestParseTargetsAndHash`.
  - Move the handler tests from `internal/api/ingest_test.go` (NDJSONSummary, RejectedLineKeepsXID, LineNumbers, SoftFaultsCounted, BodyTooLarge, UnsupportedContentType, DBDown) to `plceventhandler_test.go`, using `MockService` where the body is service-driven.
  - Move `TestIngestConcurrentSameJob`, `TestIngestDuplicate` and `TestIngestRecordsSoftFaults` to `plceventservice_test.go`, wired with the real services on test schema `plcevent`.
  - `TestIngestBadLineMidBatchKeepsOthers`: a 3-line body where line 2 has the same xid as line 1 but a different quantity → `accepted 2`, `rejected [{line:2, code:MES-PLC-008}]`, 2 history rows.
  - Health: `TestReadyz` moved.
- [ ] **Steps 2–4:** RED → implement → gate green.
- [ ] **Step 5:** Commit `MES-2: execution/plcevent and common/health packages`.

### Task 8: Route registry, server wiring, remove `internal/`

**Files:**
- Create: `cmd/server/routes/routes.go`, `cmd/server/routes/routes_test.go`
- Modify: `cmd/server/main.go` (`datastore.Open` → `db.Up(ctx, ds.SQL())` → build the services in dependency order → `route.Mount(mux, ds, log, routes.All(...)...)`), `cmd/gendata/gen.go` (`order.NextState`, `cycle.Evaluate`, `model.*`)
- Delete: `internal/` (whatever remains)

**Interfaces:**
- Produces:
  - `routes.Registered(deps Deps) []routes.Entry`, where `Entry{Routes route.Routes; Package string}` and `Deps` holds the built handlers.
  - The marker comment `// scaffold:register` before the closing brace of the list, used by Task 10.

- [ ] **Step 1: Failing tests:**
  - `TestEveryRoutesPackageRegistered`: walk `api/` with `go/parser`; every package that declares a `Routes()` method must appear as `Entry.Package` (its import path). A failure lists the missing ones.
  - `TestIngestRouteHasNoRequestTx`: find `POST /v1/plc/events` in `Registered` → `Tx == route.TxNone`, and every `GET /v1/*` route has `Tx == route.TxRead`.
  - `TestNoDuplicatePatterns`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement and wire. `rg -n 'internal/' --type go` → no hits.
- [ ] **Step 4:** Gate → green. Stop any server on :8080 first: the MES-1 demo server and page are still running from the MES-1 worktree, so stop those two background jobs. Then `scripts/e2e.sh` → `e2e ok: 12949 cycles, 3142 passed, 9807 failed`, replay 1 `accepted 32449 / duplicates 30 / rejected 5`.
- [ ] **Step 5:** Commit `MES-2: route registry, server wiring, remove internal`.

### Task 9: Swagger docs and generated page client

**Files:**
- Modify: every `*handler.go` (swaggo annotations: `@Summary`, `@Tags <domain>`, `@Param`, `@Success <code> {object} model.X`, `@Failure` with `response.ErrorBody`, `@Router`), `cmd/server/main.go` (`@title MES PLC ingest`, `@version 1`, `@BasePath /`)
- Create: `docs/swagger/{swagger.json,swagger.yaml}` (generated, committed), `web/orval.config.ts`, `web/src/api/` (generated, committed), `Makefile` targets `swagger` and `swagger-check`
- Modify: `web/src/App.tsx` and the components to import from `web/src/api/`; delete `web/src/api.ts`

`make swagger` runs `go run github.com/swaggo/swag/cmd/swag@<pinned> init -g cmd/server/main.go -o docs/swagger --parseDependency --outputTypes json,yaml`, then `cd web && npx orval`. orval reads `../docs/swagger/swagger.json` and generates a fetch client with mode `single`, writing `web/src/api/mes.ts`. `make swagger-check` runs `make swagger && git diff --exit-code docs/swagger web/src/api`.

- [ ] **Step 1:** `make swagger-check` → fails (target missing).
- [ ] **Step 2:** Add annotations, targets and the orval config. Run `make swagger`.
- [ ] **Step 3:** Verify:
  - `jq '.paths | keys' docs/swagger/swagger.json` → exactly the 7 paths.
  - `make swagger-check` → exit 0.
  - `cd web && npx vitest run && npm run build` → pass.
  - With the server running, `cd web && npm run dev` plus a headless Chrome screenshot show the same page as before.
- [ ] **Step 4:** Commit `MES-2: swagger from handler annotations and generated page client`.

### Task 10: Scaffold generator

**Files:** `cmd/scaffold/main.go`, `cmd/scaffold/scaffold.go`, `cmd/scaffold/templates/*.tmpl` (the six files), `cmd/scaffold/scaffold_test.go`, and the Makefile target `scaffold`.

**Interfaces:**
- Produces: `scaffold.Generate(root, domain, entity string) ([]string, error)`. It writes `api/<domain>/<entity>/<entity>{handler,service,store,mock}.go` and `<entity>{handler,service}_test.go`, and inserts the entry above `// scaffold:register` in `cmd/server/routes/routes.go`. It refuses an existing package and any name that isn't `^[a-z][a-z0-9]*$`.
- `make scaffold DOMAIN=quality ENTITY=widget`.

- [ ] **Step 1: Failing test** `TestGenerateCompilesAndRegisters`:
  - Copy the repo (`go.mod`, `go.sum`, `db/`, `lib/`, `model/`, `api/`, `cmd/server/`) to `t.TempDir()`.
  - `Generate(tmp, "quality", "widget")` → 6 files.
  - `go build ./...` and `go vet ./...` in tmp succeed.
  - `go test ./cmd/server/routes/` in tmp passes, so the widget is registered.
  - `Generate` again → error. `Generate(tmp, "quality", "Bad_Name")` → error.
- [ ] **Steps 2–4:** RED → implement → `go test ./cmd/scaffold/` green, then the gate.
- [ ] **Step 5:** Commit `MES-2: entity scaffold generator`.

### Task 11: ARCHITECTURE.md, README, final verification

**Files:** Create `ARCHITECTURE.md`. Modify `README.md` (layout section, `make` targets, the one-time `docker compose down -v` note) and `Makefile` (`up`, `run`, `test`, `e2e`, `swagger`, `swagger-check`, `scaffold`).

`ARCHITECTURE.md` covers:
- The tree, with one line per directory.
- The request flow.
- The six files and what belongs in each.
- The rules: the flow, table ownership and read joins, DI via `NewService`, tx per request versus the per-line ingest exception with its rationale, errors in one place.
- How to add an entity (`make scaffold`).
- Swagger and the client generation and drift check.
- Migrations naming `<timestamp>_<TICKET>-<desc>.sql`.

- [ ] **Step 1:** Write both docs. `rg -n 'internal/' README.md ARCHITECTURE.md docs/superpowers/specs/2026-12-10-domain-layout-design.md` → only the historical mentions.
- [ ] **Step 2:** Final run:
  - `gofmt -l .` empty, `go vet ./...`
  - `MES_REQUIRE_DB=1 go test -count=1 -race ./...` and `cd db && go test ./...`
  - `make swagger-check`
  - `cd web && npx vitest run && npm run build`
  - `scripts/e2e.sh`

  Everything should pass, with the e2e numbers unchanged.
- [ ] **Step 3:** Commit `MES-2: architecture doc, README and Makefile`.
