-- +goose Up
-- "Recover my data" (FEDERATION §5): a member's request, with the signed
-- launch that proves it, for the owner or a rescuer to act on.
CREATE TABLE recovery_requests (
    link_id    bigint      NOT NULL REFERENCES backup_links (id) ON DELETE CASCADE,
    person_uid uuid        NOT NULL,
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    bot_id     bigint      NOT NULL,
    init_data  text        NOT NULL,
    status     text        NOT NULL DEFAULT 'requested' CHECK (status IN ('requested', 'done', 'refused')),
    created_at timestamptz NOT NULL,
    decided_at timestamptz,
    -- The opened personal item, while its photos are still on the way.
    person     jsonb,
    PRIMARY KEY (link_id, person_uid)
);

-- One-time access for the rescuer's program; only the hash is stored.
CREATE TABLE rescue_sessions (
    token_hash bytea       PRIMARY KEY,
    link_id    bigint      NOT NULL REFERENCES backup_links (id) ON DELETE CASCADE,
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE rescue_sessions;
DROP TABLE recovery_requests;
