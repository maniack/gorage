-- +goose Up
-- A banned person cannot erase their account by themselves, or a fraudster
-- would remove the traces: the instance admin decides.
CREATE TABLE deletion_requests (
    user_id    bigint      PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    message    text        NOT NULL DEFAULT '' CHECK (length(message) <= 1000),
    created_at timestamptz NOT NULL,
    refused_at timestamptz,
    refusal    text        NOT NULL DEFAULT '' CHECK (length(refusal) <= 1000),
    CHECK ((refused_at IS NULL) = (refusal = ''))
);
-- Erasures asked for before the ban wait for the admin, too.
INSERT INTO deletion_requests (user_id, created_at) SELECT id, now() FROM users WHERE banned_at IS NOT NULL AND delete_at IS NOT NULL;
UPDATE users SET delete_at = NULL WHERE banned_at IS NOT NULL AND delete_at IS NOT NULL;

-- +goose Down
DROP TABLE deletion_requests;
