# Architecture

The service is a layered monolith grouped by business domain. Every entity package looks
the same, so going from an endpoint to its package to its file takes no thought, and any
package can be copied as a template (or generated: `make scaffold`).

## Layout

```
cmd/
  server/main.go            load config, migrate, wire services → handlers, serve
  server/routes/routes.go   THE route registry (a test fails if an api package is missing)
  plcsim/                   mock PLC (send / cycle / replay)
  gendata/                  builds the v2 dummy dataset
  scaffold/                 generates a new entity package
api/<domain>/<entity>/      one package per entity, grouped by domain:
  execution/                runtime / shop floor: plcevent (ingest), order
  quality/                  cycle (5–15 min judgement), fault (bad PLC data), analytics
  design/                   master data: event (type registry), part, customer, actor, masterdata (bulk load)
  common/                   health, benchmark (live software metrics, capacity tests), tracing
model/                      plain structs (json / db / validate tags); no logic, no api imports
lib/                        shared plumbing only: reqctx, route, errorhandler, response,
                            datastore, testdb, metrics (Prometheus), tracing (spans, async recorder)
ops/prometheus.yml          Prometheus scrape config (docker compose)
db/                         its own Go module: goose migrations + migrator
docs/swagger/               generated OpenAPI spec (committed)
web/                        React page; web/src/api/ is the generated client (committed)
```

## A request

```
router → route.Wrap → handler → Service interface → store → Postgres
```

- `route.Wrap` assigns the request id (`X-Request-ID`), attaches a logger, opens the
  request's transaction (`Tx: route.TxRead`), writes the JSON response, maps errors to HTTP
  status through `lib/errorhandler`, and logs `request_completed`.
- `reqctx.Context` carries the request id, logger, HTTP request and transaction. `rc.Tx()`
  is the transaction every store call in that request uses.

## The six files of an entity package (`x`)

| File | Layer | Contains |
|---|---|---|
| `xhandler.go` | HTTP | `Routes()` and thin handlers (parse params → call service → return), each with swaggo annotations. Handlers return concrete types via `route.Typed`. |
| `xservice.go` | Business logic | `type Service interface`, its unexported implementation, `NewService(deps...) Service`. All validation and orchestration. |
| `xstore.go` | Data access | Always present. Unexported `db*` functions with explicit SQL on `rc.Tx()`. No logic. |
| `xmock.go` | Test double | `MockService` implementing `Service`. |
| `xhandler_test.go` | Handler tests | Routes, status codes, param parsing, with `MockService`. |
| `xservice_test.go` | Service tests | Business rules against a real database (`lib/testdb`). |

Master-data packages without endpoints (`design/*`) have no handler until they need one.

## Rules

1. **Never skip a layer, never call another package's store.** Need another entity? Inject
   its `Service` into your `NewService`.
2. **Table ownership.** Each table has one package that writes it: `event` → design/event,
   `part` → design/part, `customer` → design/customer, `actor` → design/actor,
   `manufacturing_order` and `manufacturing_order_event` → execution/order, `cycle` →
   quality/cycle, `ingest_fault` → quality/fault. A store may *read* other tables in joins.
3. **Dependencies are injected** through constructors. No package-level mutable state; tests
   pass a `MockService` to the handler.
4. **Transactions.** Read endpoints: one read-only transaction per request (`TxRead`).
   **Ingest is the exception** (`TxNone`): `plcevent` opens one transaction per line and
   passes a line-scoped context to every service it calls. One bad line must not fail the
   batch, and order row locks must stay short so machines posting at once don't deadlock.
   Inside a line, rows are always taken in the order customer → part → actor → order →
   component part.
5. **Errors** are typed codes in `lib/errorhandler` (`MES-PLC-0xx` rejected line,
   `MES-PLC-1xx` accepted with a fallback, `MES-REQ-*`, `MES-DB-*`) mapped to HTTP status in
   one place. A client-facing `Message` is separate from the internal cause, which is logged
   and never returned.
6. **Metrics.** `route.Mount` measures every route (count, latency, in-flight) with bounded
   labels (the route pattern, a status class). Ingest reports line outcomes. A request the
   client abandons is `499`, not a 5xx. Analytics endpoints read only; they never write.
   Capacity tests run a second ingest stack on the scratch schema `mes_bench`, which records
   no metrics and logs nothing, so a test never touches real data or skews the live numbers.
7. **Master data is checked, not created.** Ingest looks customers, parts and components up
   (`Lookup`) and rejects unknown ones (`MES-PLC-010/011/012`); only `POST /v1/master` creates
   them. Actors (operators, machines) are still created on first sight.
8. **Tracing.** `plcevent` builds one trace per line (`lib/tracing.Builder`), timing each step
   as a span, and hands it to `lib/tracing.Recorder`, which never blocks: it queues, writes
   batches with `COPY` in the background, and drops (and counts) if the queue is full. The
   `tracing` package owns the `trace` table, serves search/detail/summary, and prunes to
   `MES_TRACE_KEEP`.
9. **Schema changes are migrations** in `db/migrations`, named
   `<timestamp>_<TICKET>-<description>.sql`. App code never edits schema; the server runs
   `db.Up` at start. Reference data (event types, the `admin` actor) is seeded by migration.

## Adding an entity

```sh
make scaffold DOMAIN=quality ENTITY=widget
```

This writes the six files plus `model/widget.go` and registers the handler in
`cmd/server/routes/routes.go` and `cmd/server/main.go`. Then add a migration for its table,
replace the placeholder SQL in `widgetstore.go`, and run `make swagger`.

## API docs and the page's client

`make swagger` regenerates `docs/swagger/` from the handler annotations, then the page's
TypeScript client (`web/src/api/mes.ts`, orval). `make swagger-check` fails if either is
stale, so the docs and client can't drift from the code.

## Tests

Each package's database tests get their own schema in `mes_test` (`lib/testdb`), so
`go test -race ./...` runs packages in parallel without touching each other's data. Set
`MES_REQUIRE_DB=1` to fail instead of skip when Postgres is down.
