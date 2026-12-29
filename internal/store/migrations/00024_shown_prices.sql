-- +goose Up
-- The price history is public; prices that only a draft had are not.
-- Rows from before this migration may be of a draft: they stay hidden.
ALTER TABLE listing_price_history ADD COLUMN shown boolean NOT NULL DEFAULT false;
-- For drafts: the current price was published before the listing was withdrawn.
-- Without it, a price changed while in draft would disappear from the history.
ALTER TABLE listings ADD COLUMN price_was_shown boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE listings DROP COLUMN price_was_shown;
ALTER TABLE listing_price_history DROP COLUMN shown;
