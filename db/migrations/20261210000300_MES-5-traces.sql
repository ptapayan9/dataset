-- +goose Up
-- One row per ingested PLC line: identity, outcome and timed spans (owned by api/common/tracing).
CREATE TABLE trace (
    id           text PRIMARY KEY,           -- xid: sorts by time
    request_id   text NOT NULL,
    run_id       text NOT NULL DEFAULT '',
    line         integer NOT NULL,
    xid          text NOT NULL DEFAULT '',
    event_type   text NOT NULL DEFAULT '',
    job_id       text NOT NULL DEFAULT '',
    part_id      text NOT NULL DEFAULT '',
    customer_id  text NOT NULL DEFAULT '',
    machine_id   text NOT NULL DEFAULT '',
    cycle_id     text NOT NULL DEFAULT '',
    component_id text NOT NULL DEFAULT '',
    status       text NOT NULL,
    code         text NOT NULL DEFAULT '',
    message      text NOT NULL DEFAULT '',
    started_at   timestamptz NOT NULL,
    duration_us  bigint NOT NULL,
    spans        jsonb NOT NULL,
    soft_faults  jsonb NOT NULL DEFAULT '[]',
    payload      text NOT NULL DEFAULT ''
);
CREATE INDEX trace_started_idx ON trace (started_at DESC);
CREATE INDEX trace_status_idx ON trace (status, id DESC);
CREATE INDEX trace_code_idx ON trace (code, id DESC) WHERE code <> '';
CREATE INDEX trace_job_idx ON trace (job_id, id DESC);
CREATE INDEX trace_xid_idx ON trace (xid);
CREATE INDEX trace_request_idx ON trace (request_id);
CREATE INDEX trace_run_idx ON trace (run_id, id DESC) WHERE run_id <> '';
CREATE INDEX trace_cycle_idx ON trace (cycle_id) WHERE cycle_id <> '';
