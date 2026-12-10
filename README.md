# MES: PLC cycle ingest

A small **Manufacturing Execution System (MES)** for a die-shop style floor. Machines (PLCs)
report what they're doing: a job was created, a tool is ready, a cycle started, a cycle
finished, a part passed inspection. The MES turns that stream into one trustworthy record:
where each manufacturing order stands, which components were made on which machine, how long
each cycle took, and which PLC data was wrong.

This repo has three pieces you can run locally:

| Piece | What it does |
|---|---|
| **Mock PLC** (`cmd/plcsim`) | Pretends to be the machines. Sends single events, a start/finish cycle, or replays a whole dataset with every machine posting at the same time. |
| **MES service** (`cmd/server`) | Go service plus Postgres. Validates each event, stores it, keeps every order's state, pairs cycle starts with completions, and judges each cycle against the expected 5–15 minutes. |
| **Cycle page** (`web/`) | React page showing passed and failed cycles per machine, and for failed ones, how long they took and where the time went. |

The design doc is `docs/superpowers/specs/2026-12-10-plc-cycle-ingest-design.md`. A visual tour of
every view, with screenshots, is in **[docs/MES-overview.html](docs/MES-overview.html)**: a single
self-contained file you can open in a browser or send by email.

## How it works

```
 Mock PLCs (one goroutine per machine)          MES service (Go)                 Postgres
 ┌──────────┐                                  ┌───────────────────────┐        ┌──────────────────────────┐
 │ press_01 │──┐                               │ 1. parse + validate   │        │ manufacturing_order      │
 │ press_02 │──┼── POST /v1/plc/events ───────▶│ 2. dedupe on xid      │───────▶│ manufacturing_order_event│
 │ press_03 │──┤   (JSON or NDJSON batches)    │ 3. lock order, update │        │ cycle, part, customer,   │
 │   ...    │──┘                               │    state, pair cycles │        │ actor, event, ingest_fault│
 └──────────┘                                  └──────────┬────────────┘        └──────────────────────────┘
                                                          │ GET /v1/cycles, /v1/orders, /v1/analytics/*
                                                          ├──────────────▶ Cycle page (React, :5173)
                                                          │ GET /metrics (every 5 s)
                                                          ▼
                                                 Prometheus (:9090)
```

- **Event types are a fixed list** (the `event` table: `job_created`, `tool_ready`,
  `cycle_start`, `cycle_completed` and the rest, 15 in all). A PLC can't invent new ones. An
  unknown type is rejected.
- **The manufacturing order owns the state.** Each `job_id` is one `manufacturing_order` row
  with a state of `WIP`, `HOLD_NC`, `COMPLETED` or `SCRAP`. Every accepted event is also kept
  as history in `manufacturing_order_event`. An event that arrives late is stored but never
  moves an order backwards.
- **Orders are long-lived; cycles are per component.** An order can stay open for months.
  Each cycle makes one specific component of the order (a `part` row whose parent is the
  order's part). A cycle that takes 5–15 minutes is **passed**; anything else is **failed**.
  A failed cycle is a finding, not an error: it's still stored.
- **Bad data is never dropped silently.**
  - A bad line (malformed, missing a field, unknown type, a conflicting duplicate) is rejected
    on its own, and the rest of the batch still goes through.
  - Fixable problems are accepted with a fallback. For example, a missing `machine_id` becomes
    `unknown`.
  - Both kinds are recorded in `ingest_fault` with a code from `lib/errorhandler`.
- **Built for many PLCs at once.**
  - Each line is written in its own short transaction that locks only that order's row.
  - Events for different jobs never wait on each other.
  - Events for the same job apply one at a time.
  - Replaying the same data twice changes nothing.

## Code layout

Code is grouped by business domain, one package per entity, each with the same six files
(handler → service → store). See **[ARCHITECTURE.md](ARCHITECTURE.md)** for the layers and
rules.

```
cmd/{server,plcsim,gendata,scaffold}   binaries; cmd/server/routes is the route registry
api/execution/{plcevent,order}         ingest, order state
api/quality/{cycle,fault,analytics}    cycle judgement, bad PLC data, analytics
api/design/{event,part,customer,actor} master data
api/common/health                      /healthz, /readyz
model/  lib/ (incl. metrics)  db/  web/  docs/swagger/  ops/prometheus.yml
```

## Run it locally

**You need:** Docker, Go 1.27+, Node 22+, and `jq` (only for the e2e script).

### 1. Start Postgres

```sh
docker compose up -d
```

This starts Postgres 16 on `localhost:5432` with user, password and database `mes`, plus a
`mes_test` database for tests.

### 2. Start the MES service

```sh
go run ./cmd/server
```

It listens on `:8080`. Tables are created on first start. Check it with
`curl localhost:8080/readyz`, which should return `{"status":"ready"}`.

### 3. Start the cycle page

```sh
cd web && npm install && npm run dev
```

Open **http://localhost:5173**. The page polls the service every 5 seconds, so leave it open
while you send data.

### 4. Send data with the mock PLC

Single events and cycles:

```sh
# a new order
go run ./cmd/plcsim send -type job_created -job job_demo -part part_9000 -customer cust_demo -qty 50 \
  -meta '{"priority":"high","facility":"la_01"}'

# a 12-minute cycle: passes
go run ./cmd/plcsim cycle -job job_demo -part part_9000 -machine press_01 -component part_9000-c01 -duration 12m -qty 5

# a 27-minute cycle: fails, 12m over the window
go run ./cmd/plcsim cycle -job job_demo -part part_9000 -machine press_01 -component part_9000-c02 -duration 27m -qty 5

# completion arrives before its start: still pairs up
go run ./cmd/plcsim cycle -reverse -job job_demo -part part_9000 -machine press_02 -component part_9000-c01 -duration 9m

# a machine event without machine_id: accepted, flagged as MES-PLC-101
go run ./cmd/plcsim send -type tool_ready -job job_demo

# print the payload instead of sending it
go run ./cmd/plcsim send -dry-run -type cycle_start -job job_demo
```

To simulate the whole floor, generate the dummy dataset, load its master data, and replay it.
This sends 32,484 events with every machine posting at the same time:

```sh
go run ./cmd/gendata                                                  # writes data/plc_events_v2.jsonl, master_data.json, plc_faults.jsonl
go run ./cmd/plcsim master                                            # load customers, parts, components (required first)
go run ./cmd/plcsim replay -file data/plc_events_v2.jsonl             # as fast as it can (~20 s)
go run ./cmd/plcsim replay -file data/plc_events_v2.jsonl -rate 1s    # slowed down to watch the page fill
```

Then replay the deliberate faults (unknown parts and customers, malformed JSON, conflicting
duplicates, missing fields and so on) and look at them in the **Tracing** tab:

```sh
go run ./cmd/plcsim replay -file data/plc_faults.jsonl                # 45 lines: 33 rejected, 12 accepted (9 flagged)
```

When the production replay finishes, the page should show **12,949 cycles: 3,142 passed and 9,807
failed**. The generator writes those expected totals to `data/plc_events_v2.expected.json`.
`cmd/plcsim/README.md` lists every flag.

### Start over with an empty database

```sh
docker compose down -v && docker compose up -d   # then restart the service
```

If the service refuses to start with "database has the old schema_migrations table", the
local database predates the goose migrations: run the command above once.

### Make targets

| Target | Does |
|---|---|
| `make up` | start Postgres and Prometheus |
| `make run` | run the service |
| `make web` | run the page |
| `make test` | all Go tests (DB required) |
| `make e2e` | full replay twice, checks totals |
| `make swagger` / `make swagger-check` | regenerate API docs + page client / fail on drift |
| `make scaffold DOMAIN=… ENTITY=…` | new entity package, registered |

## Metrics and observability

The service measures itself and the shop floor.

**Service metrics (Prometheus).** The service exposes `/metrics`; `docker compose up` starts
Prometheus on **http://localhost:9090**, scraping every 5 s and keeping 7 days.

| Metric | Type | Labels | What it tells you |
|---|---|---|---|
| `mes_http_requests_total` | counter | `route`, `status` (2xx/4xx/5xx) | request rate and error rate per endpoint |
| `mes_http_request_duration_seconds` | histogram | `route` | latency per endpoint (p50/p95/p99) |
| `mes_http_requests_in_flight` | gauge | | concurrent requests |
| `mes_plc_events_total` | counter | `result` (accepted / duplicate / rejected / soft_fault) | PLC lines by outcome |
| `mes_http_request_bytes_total`, `mes_http_response_bytes_total` | counter | `route` | data in / out per endpoint |
| `mes_plc_line_stage_duration_seconds` | histogram | `stage` (parse / store) | per-line time to parse+validate vs. store |
| `go_*`, `process_*` | | | memory, goroutines, CPU, open files |

Labels are bounded (route patterns, not URLs; no job or event ids). A request the client
abandons is recorded as `499`, so it never inflates the 5xx error rate.

Example queries:

```promql
sum(rate(mes_plc_events_total[1m])) by (result)                                              # lines/s by outcome
histogram_quantile(0.95, sum(rate(mes_http_request_duration_seconds_bucket{route="POST /v1/plc/events"}[5m])) by (le))  # ingest p95
sum(rate(mes_http_requests_total{status="5xx"}[5m])) / sum(rate(mes_http_requests_total[5m]))  # error rate
```

**Analytics API**, which the page's right-hand panel and job drawer use:

| Endpoint | Shows |
|---|---|
| `GET /v1/analytics/shopfloor` | pass rate, p50/p95/p99 cycle time, where time is lost by phase, top delay reasons, presses with most failures, tools costing the most change time, top PLC alarms |
| `GET /v1/analytics/jobs/{job_id}` | one job: cycle-time timeline, components, phase split, alarms, tool changes, presses |
| `GET /v1/analytics/service` | events/s and requests/s (last minute), ingest and read latency, 5xx rate, line outcomes, uptime (works even when the database is down) |

## Tracing

The **Tracing** tab (`?view=tracing`) shows every PLC line's trip through ingest, for debugging:

- **Search** by event id (prefix), job, part, cycle, press, request id, replay run or error code,
  or click a facet: outcome (accepted / duplicate / rejected / error), error code (with a plain
  description), or replay run (`plcsim replay` sends an `X-Run-ID`). A per-minute timeline shows
  accepted, duplicate and problem lines.
- **Open a trace** to see its outcome and message, its identity (job, part, press, cycle,
  component, request and line, run) with links to every related trace, the **steps it took**
  as a waterfall (`parse`, `store.transaction`, `lookup.customer`, `lookup.part`, `order.lock`,
  `order.record_event`, `order.apply`, `cycle.record`, `fault.record_*`), each with its duration
  and, in red, the step that failed and why, any soft faults, and the **payload exactly as
  received**. `?view=tracing&trace=<id>` links straight to one trace.

Traces are written to Postgres in the background in batches (`COPY`), so ingest doesn't wait on
them; the newest `MES_TRACE_KEEP` (default 200,000) are kept. API: `GET /v1/traces`,
`GET /v1/traces/{id}`, `GET /v1/traces/summary`.

**Master data.** Customers, parts and components are master data (the `part` and `customer`
tables), loaded with `POST /v1/master` (`plcsim master`, from an ERP/PLM export in real life). A
PLC event naming an unknown part, customer or component is **rejected** (`MES-PLC-010`, `-011`,
`-012`) and traced, so the root cause is one click away. A missing `machine_id` on a machine
event is still accepted as `unknown` and flagged (`MES-PLC-101`).

## Software benchmark

The **Software Benchmark** tab (`?view=benchmark`) measures the software itself.

- **Live:** lines/s, data in/out per second, requests/s, ingest p50/p95/p99, per-line parse and
  store time, server errors, a per-endpoint latency and I/O table, the Postgres pool (in use,
  waits) and the Go runtime (goroutines, heap, GC). Source: `GET /v1/benchmark/live`.
- **Capacity test:** pick lines, concurrent clients and lines per request, then **Run
  benchmark**. Synthetic PLC batches go over real HTTP to a second ingest stack bound to the
  scratch schema `mes_bench`, so your data isn't touched. You get lines/s, MB/s, request
  p50/p95/p99, accepted/rejected/failed and parse µs/line. Runs are kept (`GET /v1/benchmark/runs`)
  and charted; one run at a time (a second gets `409`). From the command line:

  ```sh
  curl -X POST localhost:8080/v1/benchmark/runs -H 'Content-Type: application/json' \
       -d '{"lines":10000,"concurrency":8,"batch_size":100}'
  ```

Measured on a laptop (Postgres in Docker), 10,000 lines each:

| Clients × lines/request | Lines/s | MB/s | Request p95 |
|---|---|---|---|
| 2 × 50 | 1,142 | 0.60 | 93 ms |
| 8 × 100 | 2,276 | 1.19 | 373 ms |
| 16 × 250 | 2,700 | 1.42 | 1,447 ms |

Parsing is about 4 µs per line; storing is about 3 ms per line (one transaction per line,
several round trips). The database transaction is the bottleneck, and adding clients scales
throughput until the connection pool is saturated.

**Why a cycle was slow.** Failed cycles carry the phases the PLC reported (setup, tool
change, material wait, cure, operator wait) with details and alarms. Hover a phase on a cycle's
timeline to see them; click a job to open its drill-down (`?job=job_0177` is shareable). What a
PLC should send, and why, is in **[docs/plc-event-contract.md](docs/plc-event-contract.md)**.

## The dummy dataset

`cmd/gendata` turns `manufacturing_events.jsonl` (the original export) into
`data/plc_events_v2.jsonl`, using the event shape sketched in `dataset.json`:

- It adds a `cycle_start` before every `cycle_completed`, at `completed − cycle_time_seconds`.
- Each machine runs one cycle at a time. A cycle that would overlap the previous one is
  pushed back, keeping its length, so later cycles drift past their original times.
- It gives each cycle a component (`part_1020-c03`), picked from 3–6 per part.
- It adds a simulated `failure` to cycles outside 5–15 minutes: a reason, a breakdown of
  setup, tool change, material wait, cure and operator wait seconds, and the same as
  contiguous `phases` with details (tools, lots, temperatures, operators) and PLC alarms.
  These are placeholders until real PLCs report them (see the PLC contract).
- It keeps the source's 19 repeated event IDs on purpose, so the duplicate handling gets
  exercised.

## API

| Method | Path | |
|---|---|---|
| POST | `/v1/plc/events` | `application/json` (one event) or `application/x-ndjson` (batch). Returns 200 with `{request_id, accepted, duplicates, soft_faults, rejected[]}`, even when some lines are rejected. |
| GET | `/v1/cycles/summary` | totals, and pass/fail, average and p95 duration per machine |
| GET | `/v1/cycles?status=&machine_id=&job_id=&component_id=&limit=&cursor=` | list of cycles |
| GET | `/v1/orders/{job_id}` | order state, event history, per-component results |
| GET | `/v1/faults/summary` | ingest fault counts by code |
| GET | `/v1/analytics/shopfloor`, `/v1/analytics/jobs/{job_id}`, `/v1/analytics/service` | analytics (see Metrics and observability) |
| GET | `/metrics` | Prometheus metrics |
| POST | `/v1/master` | load master data (customers, parts with components) |
| GET | `/v1/traces`, `/v1/traces/{id}`, `/v1/traces/summary` | ingest traces (see Tracing) |
| GET | `/healthz`, `/readyz` | liveness, and database readiness |

Every response carries an `X-Request-ID`, which also appears in the service's logs. Send a
valid XID in that header to choose it yourself.

Error codes:
- `MES-PLC-0xx`: the line was rejected.
- `MES-PLC-1xx`: the line was accepted with a fallback.
- `MES-REQ-*` and `MES-DB-*`: the whole request failed. `MES-REQ-006` (401) means a write was sent
  without the ingest token.

## Configuration

| Env | Default |
|---|---|
| `MES_HTTP_ADDR` | `:8080` |
| `MES_DATABASE_URL` | `postgres://mes:mes@localhost:5432/mes?sslmode=disable` |
| `MES_DB_MAX_CONNS` | `20` |
| `MES_MAX_BODY_BYTES` | `10485760` |
| `MES_CYCLE_MIN` / `MES_CYCLE_MAX` | `5m` / `15m` |
| `MES_TRACE_KEEP` | `200000` |
| `MES_INGEST_TOKEN` | unset: writes are open. Set it, and every write needs `Authorization: Bearer <token>` (401 `MES-REQ-006` otherwise); reads stay public. |
| `MES_WEB_DIR` | unset. Set it to the built page (`web/dist`) to serve it at `/`, as the Docker image does. |

## Deploy to AWS

`infra/` has Terraform for an EKS cluster, Postgres (RDS) and the service behind a public load
balancer, plus a `Dockerfile` for the image (`make image-push`). The mock PLC on your laptop then
sends to the public URL with the ingest token. Step-by-step: [infra/README.md](infra/README.md).

## Tests

```sh
MES_REQUIRE_DB=1 go test -race ./...    # DB tests use per-package schemas in mes_test; without MES_REQUIRE_DB they skip if Postgres is down
(cd db && go test ./...)                 # migrations (separate module)
make swagger-check                       # API docs and page client match the code
cd web && npx vitest run && npm run build
scripts/e2e.sh                           # replays the full dataset twice and checks the totals; port 8080 must be free
```

## Troubleshooting

- **`address already in use` on :8080**: another service is still running. Stop it, or set
  `MES_HTTP_ADDR=:8081` and point the mock PLC at it with `-url http://localhost:8081`. The
  page proxies to `:8080`, so change `web/vite.config.ts` too.
- **The page says "service unreachable"**: the Go service isn't running on `:8080`.
- **Port 5432 is taken**: another Postgres is running locally. Stop it, or change the port
  mapping in `docker-compose.yml` and `MES_DATABASE_URL`.
