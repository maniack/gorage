-- +goose Up
ALTER TABLE deals
    -- The most the buyer had consented to when the seller reserved.
    ADD COLUMN consent_price numeric,
    -- The buyer cancelled because the price was above that: on trust cards
    -- this cancellation is the seller's.
    ADD COLUMN cancelled_for_price boolean NOT NULL DEFAULT false;
-- The erasure is due but waits for moderators to look at a report, at most
-- until then.
ALTER TABLE users ADD COLUMN delete_held_until timestamptz;

-- +goose Down
ALTER TABLE users DROP COLUMN delete_held_until;
ALTER TABLE deals DROP COLUMN cancelled_for_price, DROP COLUMN consent_price;
