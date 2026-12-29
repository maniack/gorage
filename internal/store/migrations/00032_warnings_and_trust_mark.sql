-- +goose Up
-- A moderator's warning, or an instance admin's (community_id NULL). It blocks
-- nothing, but counts against the mark below.
CREATE TABLE warnings (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id      bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    community_id bigint      REFERENCES communities (id) ON DELETE CASCADE,
    issued_by    bigint      REFERENCES users (id) ON DELETE SET NULL,
    reason       text        NOT NULL CHECK (length(reason) BETWEEN 1 AND 1000),
    created_at   timestamptz NOT NULL,
    withdrawn_at timestamptz
);
CREATE INDEX warnings_user_idx ON warnings (user_id);

-- The "reliable member" mark. trusted_due: the score says otherwise now, and
-- the mark changes then; the random delay hides which deed changed it.
ALTER TABLE users
    ADD COLUMN trusted     boolean NOT NULL DEFAULT false,
    ADD COLUMN trusted_due timestamptz;

-- +goose Down
ALTER TABLE users DROP COLUMN trusted_due, DROP COLUMN trusted;
DROP TABLE warnings;
