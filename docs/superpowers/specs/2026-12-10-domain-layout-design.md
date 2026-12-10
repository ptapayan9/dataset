# Domain-grouped layout refactor — Design

- **Date:** 2026-12-10
- **Status:** ready for approval
- **Ticket / branch:** MES-2 / `MES-2-domain-layout` (worktree `.claude/worktrees/MES-2-domain-layout`)
- **Builds on:** `2026-12-10-plc-cycle-ingest-design.md` (MES-1, merged)

## 1. Intent

The user wants the repo laid out the way a mature, domain-grouped Go codebase is: code grouped
by business area, one package per entity, the same set of files in every entity package, a
strict layer flow, one route registry, generated API docs, and a generator for new entities.
The goal is predictability: going from an endpoint to its package to its file takes no
thought, and new contributors and AI agents can copy any entity package. **Behaviour does not
change**: same endpoints, same wire format, same error codes, same e2e numbers.

The repo is public: copy the *pattern* only. No names or internals of the codebase the
pattern was taken from.

## 2. Goals / non-goals / anti-goals

**Goals**
- Layout and conventions in §4–§6, applied to every endpoint the service has today.
- Route registry with a test that fails if an api package isn't registered.
- Swagger generated from handler annotations; the React page's API client generated from it;
  a check that fails on drift.
- `db/` as its own Go module with goose migrations and the migrator.
- A scaffold generator that creates a new entity package and registers its routes.
- `ARCHITECTURE.md` explaining the layers and rules.

**Non-goals**
- New features, auth, async consumers (no message bus exists; `async/` is not created).
- Changing `cmd/plcsim` (beyond nothing) or the PLC wire contract.
- CI setup (none exists); drift checks are make targets.

**Anti-goals**
- Any change to e2e results (12,949 / 3,142 / 9,807; 32,449 accepted, 30 duplicates, 5 rejected).
- One transaction per request on the ingest path (see §5).
- Response bodies or status codes changing for existing clients (plcsim, the page).

## 3. Approaches considered

| | Approach | Trade-off | Decision |
|---|---|---|---|
| 1 | Move code incrementally into the new layout, one entity at a time, keeping all tests and e2e green after each step | More steps; every step reviewable and safe | **Chosen** |
| 2 | Rewrite into the new layout in one go | Faster to type; one huge unreviewable diff, regressions hard to locate | Rejected |

User decisions: per-line transactions for ingest (per-request elsewhere); all extras
(route registry + test, Swagger, goose + `db/` module, scaffold generator); one flat
`model/` package; ticket MES-2.

## 4. Layout

```
cmd/
  server/main.go                 # load config, open datastore, run migrations, build BLs, serve
  server/routes/routes.go        # THE route registry: []struct{Routes route.Routes; Package string}
  server/routes/routes_test.go   # fails if any api/** package with a Routes() is not registered
  plcsim/                        # unchanged
  gendata/                       # unchanged behaviour; imports rules from api packages
  scaffold/                      # entity generator (§7)
api/
  execution/                     # runtime / shop floor
    plcevent/                    # POST /v1/plc/events — parse, validate, dedupe, per-line tx
    order/                       # GET /v1/orders/{job_id}; order state rules (NextState)
  quality/
    cycle/                       # GET /v1/cycles, /v1/cycles/summary; pairing + 5–15 min rule
    fault/                       # GET /v1/faults/summary; recording ingest faults
  design/                        # master data, no endpoints yet
    event/                       # event-type registry: service loads it at startup, keeps it in the struct
    part/  customer/  actor/     # find-or-create service + store (component parts live in part/)
  common/
    health/                      # /healthz, /readyz
model/                           # plain structs: db/json/validate tags, no logic, no api imports
db/                              # separate module github.com/ptapayan9/dataset/db
  go.mod
  migrations/20261210000000_MES-1-init.sql   # today's 001_init.sql, goose format
  migrator.go                    # Up(ctx, *sql.DB) using goose + embed
lib/
  reqctx/                        # request id, logger, path/query params, Tx()
  route/                         # Route type, Wrap
  errorhandler/                  # typed codes (today's plc errors) → HTTP status, one place
  response/                      # JSON writers, error body
  datastore/                     # pgx pool, InTx helper
docs/swagger/                    # generated OpenAPI spec (committed)
web/src/api/                     # generated client (committed)
Makefile                         # up, run, test, e2e, swagger, swagger-check, scaffold
ARCHITECTURE.md
```

`internal/` is removed; everything in it moves into the packages above.

## 5. Layers and flow

**Table ownership:** each table has one owning package, the only one that writes it:
`event` → design/event, `part` → design/part, `customer` → design/customer, `actor` →
design/actor, `manufacturing_order` + `manufacturing_order_event` → execution/order, `cycle` →
quality/cycle, `ingest_fault` → quality/fault. A store may **read** other packages' tables in
joins (so `/v1/cycles` and `/v1/orders/{job_id}` keep their single queries and exact response
bodies), but only writes its own. *(my call)*

`router → route.Wrap → handler → Service interface → store → Postgres`. Never skip a
layer; never call another package's store (go through its Service).

- **`reqctx.Context`** carries request id, logger, path/query params and the transaction.
  `rc.Tx()` returns the current transaction.
- **Read endpoints:** one transaction per request (read-only), opened by `route.Wrap`.
- **Ingest (the one exception, user decision):** the plcevent service opens one transaction per
  line via `datastore.InTx`, and passes a line-scoped `reqctx.Context` to the injected order /
  cycle / part / customer / actor / fault services, so all their store calls for that line share it.
  Rationale (also in ARCHITECTURE.md): one bad line must not fail the batch, and order row
  locks must stay short so concurrent machines don't deadlock. Lock order stays
  customer → part → actor → order → component part.
- **Dependency injection:** every service is a struct built by `NewService` taking the
  Service interfaces it needs. No package-level test globals; handlers take their Service as
  a constructor argument, so tests pass a `MockService`.

## 6. Entity package files

Names are generic Go equivalents of the pattern's (user decision: nothing in this public repo
should read as copied from the source codebase). For entity `x` (lowercase package, no
underscores):

| File | Layer | Contents |
|---|---|---|
| `xhandler.go` | HTTP | `Routes() route.Routes` returning `route.Route{Name, Method, Pattern, Handler, SuccessStatus}`; thin handlers (parse params → call service → return) with swaggo annotations |
| `xservice.go` | Business logic | `type Service interface{...}` + implementation struct + `NewService(...)`. All validation and orchestration |
| `xstore.go` | Data access | **Always present.** Unexported `db*` funcs with explicit SQL on `rc.Tx()`. No business logic |
| `xmock.go` | Test double | `MockService` implementing `Service` |
| `xhandler_test.go` | Handler tests | routes, status codes, param parsing with `MockService` |
| `xservice_test.go` | Service tests | business rules against the package's test schema (`lib/testdb`) |

Master-data packages with no endpoints (`design/*`) have service, store, mock and
service_test only; a handler is added when an endpoint exists. *(my call)*

Errors: typed codes in `lib/errorhandler` (today's `MES-*` codes unchanged), mapped to HTTP
status in one place.

## 7. Tooling

- **Swagger:** swaggo annotations on handlers; `make swagger` generates `docs/swagger/` and
  then the TypeScript client in `web/src/api/`; `make swagger-check` regenerates and fails if
  `git diff` shows changes. The page imports only the generated client.
- **Seed data is a migration:** the 15 event types and the `admin` actor move from startup
  code into a goose migration (`…_MES-2-seed-registry.sql`). `scripts/e2e.sh` stops truncating
  `actor` wholesale and keeps `admin` (`DELETE FROM actor WHERE source_id <> 'admin'`), so it no
  longer relies on a restart to re-seed. *(my call)*
- **Test databases:** shared helper `lib/testdb.New(t, schema)` gives each package its own
  Postgres schema in `mes_test` (`search_path` in the DSN), runs `db.Up` into it and truncates
  its tables. Packages run in parallel under `go test -race ./...` without touching each
  other's data. Skips when Postgres is down unless `MES_REQUIRE_DB` is set. *(my call)*
- **Migrations:** goose, files `<timestamp>_<TICKET>-<desc>.sql` in `db/migrations`, embedded;
  the server calls `db.Up` at start (keeps "works with no setup"). App code never edits schema.
  Existing local databases need `docker compose down -v` once (old `schema_migrations`
  table is not carried over). *(my call — local only, nothing deployed)*
- **Scaffold:** `make scaffold DOMAIN=quality ENTITY=widget` runs `cmd/scaffold`, which writes
  the six files from templates and adds the package to `routes.go` (at a marker comment).
  The route-registry test catches a missed registration either way.

## 8. Constraints

- Go 1.27, Postgres 16, pgx/v5. New deps: `github.com/pressly/goose/v3`,
  `github.com/swaggo/swag` (CLI + annotations), a TS client generator in `web/` dev deps.
- Main module uses `replace github.com/ptapayan9/dataset/db => ./db`.
- Commits `MES-2: …`; no Claude credit lines.
- Every step ends with `MES_REQUIRE_DB=1 go test -race ./...` green; final step also
  `scripts/e2e.sh` with unchanged numbers and the page building from the generated client.

## 9. Left to the builder

Order of moves, exact reqctx API, TS client generator choice (must accept swag's
output, converting to OpenAPI 3 if needed), template details, Makefile target names beyond
those listed.
