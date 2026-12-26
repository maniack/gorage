-- +goose Up
CREATE TABLE listings (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    seller_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title        text        NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
    description  text        NOT NULL DEFAULT '' CHECK (length(description) <= 5000),
    -- The category list lives in code (internal/catalog) so it can grow without a migration.
    category     text        NOT NULL,
    condition    text        NOT NULL CHECK (condition IN ('new', 'like_new', 'good', 'fair', 'for_parts')),
    price_type   text        NOT NULL CHECK (price_type IN ('fixed', 'negotiable', 'free')),
    price_amount numeric,
    currency     char(3),
    visibility   text        NOT NULL DEFAULT 'communities' CHECK (visibility IN ('communities', 'instance')),
    status       text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'reserved', 'sold', 'archived', 'hidden')),
    -- Both configurations: 'simple' matches any word as typed (brands,
    -- English, numbers), 'russian' matches Russian word forms (стул ↔ стулья).
    search       tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('simple'::regconfig, title), 'A') ||
        setweight(to_tsvector('russian'::regconfig, title), 'A') ||
        setweight(to_tsvector('simple'::regconfig, description), 'B') ||
        setweight(to_tsvector('russian'::regconfig, description), 'B')
    ) STORED,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    bumped_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT listings_price_check CHECK (
        (price_type = 'free' AND price_amount IS NULL AND currency IS NULL) OR
        (price_type <> 'free' AND price_amount > 0 AND currency ~ '^[A-Z]{3}$')
    )
);

CREATE INDEX listings_search_idx ON listings USING gin (search);
-- The feed: newest first by bump time, cursor on (bumped_at, id).
CREATE INDEX listings_feed_idx ON listings (bumped_at DESC, id DESC) WHERE status IN ('active', 'reserved');
CREATE INDEX listings_seller_idx ON listings (seller_id, bumped_at DESC);

CREATE TABLE listing_communities (
    listing_id   bigint NOT NULL REFERENCES listings (id) ON DELETE CASCADE,
    community_id bigint NOT NULL REFERENCES communities (id) ON DELETE CASCADE,
    PRIMARY KEY (listing_id, community_id)
);

CREATE INDEX listing_communities_community_idx ON listing_communities (community_id, listing_id);

CREATE TABLE favorites (
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    listing_id bigint      NOT NULL REFERENCES listings (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, listing_id)
);

CREATE INDEX favorites_listing_idx ON favorites (listing_id);

-- +goose Down
DROP TABLE favorites;
DROP TABLE listing_communities;
DROP TABLE listings;
