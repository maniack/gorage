-- +goose Up
CREATE TABLE reports (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    reporter_id  bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    target_type  text        NOT NULL CHECK (target_type IN ('listing', 'user')),
    target_id    bigint      NOT NULL,
    -- Whose moderators handle it.
    community_id bigint      NOT NULL REFERENCES communities (id) ON DELETE CASCADE,
    reason       text        NOT NULL CHECK (length(reason) BETWEEN 1 AND 1000),
    status       text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'actioned', 'dismissed')),
    resolved_by  bigint      REFERENCES users (id) ON DELETE SET NULL,
    resolved_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- One open report per reporter and target.
CREATE UNIQUE INDEX reports_one_open_idx ON reports (reporter_id, target_type, target_id) WHERE status = 'open';
CREATE INDEX reports_queue_idx ON reports (community_id, status, created_at DESC);

-- +goose Down
DROP TABLE reports;
