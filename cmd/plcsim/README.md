# plcsim

Simulates PLCs posting events to the ingest service (`POST /v1/plc/events`).
Every command takes `-url` (default `http://localhost:8080`), `-timeout` (default `10s`),
`-token` (default `$MES_INGEST_TOKEN`; sent as `Authorization: Bearer <token>`, needed when the
service has a token set, as the AWS deployment does) and `-dry-run` (print the request body to
stdout instead of sending it).

```sh
go build -o bin/plcsim ./cmd/plcsim   # or: go run ./cmd/plcsim <command> ...
```

## send: one event

```sh
bin/plcsim send -type job_created -job job_0080 -part part_1015 -customer cust_nimbus \
  -material carbon_fiber_epoxy -qty 182 \
  -meta '{"tool_id":"tool_36"}'

bin/plcsim send -type inspection_failed -job job_0080 -machine qc_02 -qty 2 -actor insp_07 \
  -meta '{"defect_code":"delamination"}' -time 2026-07-09T06:38:58Z

# resend the same xid to test dedupe
bin/plcsim send -type job_started -job job_0080 -machine press_04 -xid evt_test_0001

# no -machine sends machine_id null (machine_id_missing soft fault)
bin/plcsim send -type tool_ready -job job_0080 -dry-run
```

`-type` must be one of the 15 registered types. `xid` is generated (`evt_<hex>`) unless `-xid`
is given; `actor_id` defaults to the machine, else `admin`. There are no flags for the
top-level `target_*` fields or the `customer{}` object; `-meta` only fills `metadata`.

## cycle: cycle_start + cycle_completed

```sh
# passes (inside 5-15 min)
bin/plcsim cycle -job job_0080 -part part_1020 -machine press_04 -component part_1020-c03 -duration 12m -qty 7

# fails (too long)
bin/plcsim cycle -job job_0080 -part part_1020 -machine press_04 -component part_1020-c03 -duration 28m

# completion arrives before start
bin/plcsim cycle -job job_0080 -machine press_04 -component part_1020-c03 -reverse
```

Completion is stamped now and start is now minus `-duration`. Both share one `metadata.cycle_id`;
completion carries `cycle_time_seconds` and the quantity.

## replay: a file as concurrent PLCs

```sh
bin/plcsim replay -file data/plc_events_v2.jsonl
bin/plcsim replay -file data/plc_events_v2.jsonl -batch 100 -lanes 4 -rate 200ms
bin/plcsim replay -file data/plc_events_v2.jsonl -shuffle -limit 1000
bin/plcsim replay -file data/plc_events_v2.jsonl -dry-run -limit 10
```

Lines are grouped by `machine_id` (null or missing goes to the `mes` lane), one goroutine per
lane, NDJSON batches in file order. The summary goes to stderr. The exit code is 1 if any
batch failed.
