-- +goose Up
-- The other side accepted this offer (DESIGN §3 step 4). It counts while no
-- newer offer follows.
ALTER TABLE messages
    ADD COLUMN accepted_at timestamptz,
    ADD CONSTRAINT messages_accepted_offer_check CHECK (accepted_at IS NULL OR offer_amount IS NOT NULL);
CREATE INDEX messages_offers_idx ON messages (conversation_id, id DESC) WHERE offer_amount IS NOT NULL;
-- 00017 leaves message updates alone for the read marks; accepting is refused.
CREATE TRIGGER refuse_moved_accept BEFORE UPDATE OF accepted_at ON messages FOR EACH ROW EXECUTE FUNCTION refuse_moved();

-- Prices a listing had before its seller changed them; the current one is in
-- listings. Changes made before this migration are unknown.
CREATE TABLE listing_price_history (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    listing_id   bigint      NOT NULL REFERENCES listings (id) ON DELETE CASCADE,
    price_type   text        NOT NULL,
    price_amount numeric,
    currency     char(3),
    replaced_at  timestamptz NOT NULL
);
CREATE INDEX listing_price_history_listing_idx ON listing_price_history (listing_id, replaced_at);

-- +goose Down
DROP TABLE listing_price_history;
DROP TRIGGER refuse_moved_accept ON messages;
DROP INDEX messages_offers_idx;
ALTER TABLE messages DROP COLUMN accepted_at;
