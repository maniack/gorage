-- +goose Up
CREATE TABLE conversations (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    listing_id      bigint      NOT NULL REFERENCES listings (id) ON DELETE CASCADE,
    buyer_id        bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_message_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (listing_id, buyer_id)
);

CREATE INDEX conversations_buyer_idx ON conversations (buyer_id, last_message_at DESC);
CREATE INDEX conversations_listing_idx ON conversations (listing_id, last_message_at DESC);

CREATE TABLE messages (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    conversation_id bigint      NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    author_id       bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    body            text        NOT NULL CHECK (length(body) <= 2000),
    -- An offer, in the listing's currency.
    offer_amount    numeric CHECK (offer_amount > 0),
    created_at      timestamptz NOT NULL DEFAULT now(),
    read_at         timestamptz,
    CHECK (body <> '' OR offer_amount IS NOT NULL)
);

CREATE INDEX messages_conversation_idx ON messages (conversation_id, id DESC);
-- Unread counters: messages not yet read, per conversation.
CREATE INDEX messages_unread_idx ON messages (conversation_id, author_id) WHERE read_at IS NULL;

-- +goose Down
DROP TABLE messages;
DROP TABLE conversations;
