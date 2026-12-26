-- +goose Up
-- Two-sided confirmation of the hand-over (DESIGN §3 step 6).
ALTER TABLE deals
    ADD COLUMN seller_confirmed_at timestamptz,
    ADD COLUMN buyer_confirmed_at  timestamptz,
    ADD COLUMN auto_completed      boolean NOT NULL DEFAULT false,
    ADD COLUMN cancelled_by        bigint REFERENCES users (id) ON DELETE SET NULL;

-- Deals completed before this migration were confirmed by the seller alone,
-- the only way there was; keep counting them.
UPDATE deals SET seller_confirmed_at = closed_at, buyer_confirmed_at = closed_at WHERE status = 'completed';

-- Waiting for the other side's confirmation (the auto-completion job).
CREATE INDEX deals_half_confirmed_idx ON deals (coalesce(seller_confirmed_at, buyer_confirmed_at))
    WHERE status = 'reserved' AND (seller_confirmed_at IS NOT NULL OR buyer_confirmed_at IS NOT NULL);

-- Moderation journal (DESIGN "Transparency without personal data"): no
-- names, only the target's trust numbers; a SHA-256 hash chain per community.
CREATE TABLE mod_journal (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    community_id bigint      NOT NULL REFERENCES communities (id) ON DELETE CASCADE,
    action       text        NOT NULL,
    reason       text        NOT NULL DEFAULT '' CHECK (length(reason) <= 1000),
    target       jsonb       NOT NULL,
    created_at   timestamptz NOT NULL,
    prev_hash    bytea       NOT NULL,
    hash         bytea       NOT NULL UNIQUE
);
CREATE INDEX mod_journal_community_idx ON mod_journal (community_id, id);

-- +goose Down
DROP TABLE mod_journal;
DROP INDEX deals_half_confirmed_idx;
ALTER TABLE deals DROP COLUMN cancelled_by, DROP COLUMN auto_completed, DROP COLUMN buyer_confirmed_at, DROP COLUMN seller_confirmed_at;
