-- +goose Up
CREATE TABLE actor (
    id         text PRIMARY KEY,
    source_id  text NOT NULL UNIQUE,
    username   text,
    email      text,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL
);

-- Event-type registry. PLCs cannot add rows; changes are migrations.
CREATE TABLE event (
    id         text PRIMARY KEY,
    name       text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL
);

CREATE TABLE customer (
    id         text PRIMARY KEY,
    source_id  text NOT NULL UNIQUE,
    name       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL
);

-- Parts and their components (component rows have parent_part_id set).
CREATE TABLE part (
    id             text PRIMARY KEY,
    source_id      text NOT NULL UNIQUE,
    parent_part_id text REFERENCES part (id),
    partnumber     text NOT NULL,
    unittype       text NOT NULL DEFAULT 'EA',
    weight         numeric,
    material       text,
    created_at     timestamptz NOT NULL DEFAULT now(),
    created_by     text NOT NULL
);

CREATE TABLE manufacturing_order (
    id                  text PRIMARY KEY,
    source_id           text NOT NULL UNIQUE,
    customer_id         text REFERENCES customer (id),
    part_id             text REFERENCES part (id),
    state               text,
    last_event          text REFERENCES event (id),
    last_event_at       timestamptz,
    target_due          timestamptz,
    target_quantity     numeric,
    unit_price_estimate numeric,
    metadata            jsonb NOT NULL DEFAULT '{}',
    created_at          timestamptz NOT NULL DEFAULT now(),
    created_by          text NOT NULL
);

-- One row per accepted PLC line: the order's history.
CREATE TABLE manufacturing_order_event (
    id           text PRIMARY KEY,
    source_id    text NOT NULL UNIQUE,
    order_id     text NOT NULL REFERENCES manufacturing_order (id),
    event        text NOT NULL REFERENCES event (id),
    machine_id   text,
    actor_id     text REFERENCES actor (id),
    quantity     numeric NOT NULL DEFAULT 0,
    occurred_at  timestamptz NOT NULL,
    payload      jsonb NOT NULL,
    payload_hash text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    created_by   text NOT NULL
);
CREATE INDEX manufacturing_order_event_order_idx ON manufacturing_order_event (order_id, occurred_at);

CREATE TABLE cycle (
    id                text PRIMARY KEY,
    cycle_id          text NOT NULL UNIQUE,
    order_id          text NOT NULL REFERENCES manufacturing_order (id),
    component_part_id text NOT NULL REFERENCES part (id),
    machine_id        text,
    started_at        timestamptz,
    completed_at      timestamptz,
    duration_seconds  integer,
    cycle_time_seconds numeric, -- as reported by the PLC on completion
    quantity          numeric,
    status            text NOT NULL,
    deviation_seconds integer NOT NULL DEFAULT 0,
    failure           jsonb,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    created_by        text NOT NULL
);
CREATE INDEX cycle_status_machine_idx ON cycle (status, machine_id);
CREATE INDEX cycle_order_idx ON cycle (order_id);

-- Rejected lines and soft faults, so bad PLC data never disappears silently.
CREATE TABLE ingest_fault (
    id          text PRIMARY KEY,
    request_id  text NOT NULL,
    source_id   text,
    code        text NOT NULL,
    detail      text NOT NULL,
    payload     jsonb,
    received_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ingest_fault_code_idx ON ingest_fault (code);
