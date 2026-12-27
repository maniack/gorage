-- +goose Up
-- Servers introduce those they know to each other (FEDERATION §6).
ALTER TABLE server_identity
    ADD COLUMN introduce         boolean, -- the admin's answer; NULL: not asked yet
    ADD COLUMN announced_version bigint  NOT NULL DEFAULT 0, -- the last card everybody was told about
    ADD COLUMN farewell          boolean NOT NULL DEFAULT false; -- tell acquaintances that introductions are over

ALTER TABLE servers
    ADD COLUMN introduce     boolean     NOT NULL DEFAULT false, -- as its card says
    ADD COLUMN introduced_by bytea,
    ADD COLUMN blocked_at    timestamptz;
CREATE INDEX servers_introduced_by_idx ON servers (introduced_by);

-- Where a server was before: people may remember only that.
CREATE TABLE server_addresses (
    server_key bytea       NOT NULL REFERENCES servers (key) ON DELETE CASCADE,
    url        text        NOT NULL,
    left_at    timestamptz NOT NULL,
    PRIMARY KEY (server_key, url)
);

-- +goose Down
DROP TABLE server_addresses;
DROP INDEX servers_introduced_by_idx;
ALTER TABLE servers DROP COLUMN blocked_at, DROP COLUMN introduced_by, DROP COLUMN introduce;
ALTER TABLE server_identity DROP COLUMN farewell, DROP COLUMN announced_version, DROP COLUMN introduce;
