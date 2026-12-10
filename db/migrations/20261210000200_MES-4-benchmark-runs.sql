-- +goose Up
-- Capacity-test results (owned by api/common/benchmark).
CREATE TABLE benchmark_run (
    id                text PRIMARY KEY,
    started_at        timestamptz NOT NULL,
    lines             integer NOT NULL,
    concurrency       integer NOT NULL,
    batch_size        integer NOT NULL,
    requests          integer NOT NULL,
    duration_seconds  double precision NOT NULL,
    lines_per_second  double precision NOT NULL,
    mb_per_second     double precision NOT NULL,
    bytes_sent        bigint NOT NULL,
    accepted          integer NOT NULL,
    rejected          integer NOT NULL,
    errors            integer NOT NULL,
    latency_p50_ms    double precision NOT NULL,
    latency_p95_ms    double precision NOT NULL,
    latency_p99_ms    double precision NOT NULL,
    parse_us_per_line double precision NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX benchmark_run_started_idx ON benchmark_run (started_at DESC);
