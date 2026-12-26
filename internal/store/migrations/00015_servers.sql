-- +goose Up
-- This server's permanent identity (FEDERATION §6): one row, created on first
-- use. The key is a secret; it is in the database so that all replicas share
-- it and the ordinary backup contains it.
CREATE TABLE server_identity (
    id           boolean PRIMARY KEY DEFAULT true CHECK (id),
    private_key  bytea  NOT NULL CHECK (octet_length(private_key) = 32),
    name         text   NOT NULL,
    url          text   NOT NULL,
    card_version bigint NOT NULL
);

-- Other servers. The card is what they signed, kept as received.
CREATE TABLE servers (
    key          bytea       PRIMARY KEY CHECK (octet_length(key) = 32),
    name         text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    url          text        NOT NULL CHECK (length(url) <= 300),
    card_version bigint      NOT NULL,
    card         jsonb       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);

-- A community's backup, as either side sees it (FEDERATION §3).
--   main:   requested → approved (by the admin) → offered (the other admin
--           accepted) → connected (the owner entered the reply code)
--   backup: accepted → connected
-- and disconnected on both.
CREATE TABLE backup_links (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    side            text        NOT NULL CHECK (side IN ('main', 'backup')),
    community_id    bigint      REFERENCES communities (id) ON DELETE CASCADE, -- main side only
    community_uid   uuid        NOT NULL,
    community_title text        NOT NULL,
    server_key      bytea       REFERENCES servers (key),
    status          text        NOT NULL CHECK (status IN ('requested', 'approved', 'offered', 'accepted', 'connected', 'disconnected')),
    -- SHA-256 of the one-time pairing secret.
    secret_hash     bytea       UNIQUE,
    secret_expires  timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    connected_at    timestamptz,
    disconnected_at timestamptz,
    CHECK ((side = 'main') = (community_id IS NOT NULL)),
    CHECK (status NOT IN ('offered', 'accepted', 'connected') OR server_key IS NOT NULL)
);

-- One live link per community and server.
CREATE UNIQUE INDEX backup_links_live_idx ON backup_links (community_uid, server_key) WHERE status IN ('offered', 'accepted', 'connected');
CREATE INDEX backup_links_community_idx ON backup_links (community_id);
CREATE INDEX backup_links_server_idx ON backup_links (server_key);

-- +goose Down
DROP TABLE backup_links;
DROP TABLE servers;
DROP TABLE server_identity;
