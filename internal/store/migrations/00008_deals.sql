-- +goose Up
CREATE TABLE deals (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    listing_id   bigint      NOT NULL REFERENCES listings (id) ON DELETE CASCADE,
    buyer_id     bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    agreed_price numeric CHECK (agreed_price > 0),
    currency     char(3),
    status       text        NOT NULL DEFAULT 'reserved' CHECK (status IN ('reserved', 'completed', 'cancelled')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    closed_at    timestamptz,
    CHECK ((agreed_price IS NULL) = (currency IS NULL))
);

-- At most one reservation per listing (DESIGN §4): the race between two
-- concurrent reservations ends here.
CREATE UNIQUE INDEX deals_one_reserved_idx ON deals (listing_id) WHERE status = 'reserved';
CREATE INDEX deals_buyer_idx ON deals (buyer_id, created_at DESC);
CREATE INDEX deals_listing_idx ON deals (listing_id, created_at DESC);

CREATE TABLE waitlist (
    listing_id bigint      NOT NULL REFERENCES listings (id) ON DELETE CASCADE,
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (listing_id, user_id)
);

CREATE TABLE reviews (
    deal_id    bigint      NOT NULL REFERENCES deals (id) ON DELETE CASCADE,
    author_id  bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    target_id  bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    positive   boolean     NOT NULL,
    text       text        NOT NULL DEFAULT '' CHECK (length(text) <= 1000),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (deal_id, author_id)
);

CREATE INDEX reviews_target_idx ON reviews (target_id, created_at DESC);

-- +goose Down
DROP TABLE reviews;
DROP TABLE waitlist;
DROP TABLE deals;
