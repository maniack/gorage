-- +goose Up
-- Transactional outbox (DESIGN §10.3): rows are written in the same
-- transaction as the business change and delivered at least once.
CREATE TABLE outbox (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind            text        NOT NULL,
    payload         jsonb       NOT NULL,
    -- Optional; a second enqueue with the same key is ignored.
    dedupe_key      text        UNIQUE,
    attempts        integer     NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    lease_until     timestamptz,
    -- Fence: only the worker holding the current token may finish the row.
    lease_token     uuid,
    last_error      text,
    -- Set when delivered, or when given up after the last attempt (last_error kept).
    done_at         timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX outbox_due_idx ON outbox (next_attempt_at, id) WHERE done_at IS NULL;
CREATE INDEX outbox_done_idx ON outbox (done_at) WHERE done_at IS NOT NULL;

-- Interval jobs: one row per (job, fire time) claims the run for one replica.
CREATE TABLE job_runs (
    job        text        NOT NULL,
    fire_time  timestamptz NOT NULL,
    claimed_by text        NOT NULL,
    claimed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (job, fire_time)
);

-- Telegram inbox (PLAN step 12), stored before acknowledging.
CREATE TABLE tg_updates (
    update_id    bigint PRIMARY KEY,
    payload      jsonb       NOT NULL,
    received_at  timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz,
    attempts     integer     NOT NULL DEFAULT 0,
    last_error   text
);

-- +goose Down
DROP TABLE tg_updates;
DROP TABLE job_runs;
DROP TABLE outbox;
