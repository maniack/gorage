-- +goose Up
-- People who can open locked copies (FEDERATION §4): the owner and the
-- rescuers the owner appointed. recipient is the public half of the key they
-- made on their own computer; NULL until they give it.
CREATE TABLE rescuers (
    community_id bigint      NOT NULL,
    user_id      bigint      NOT NULL,
    recipient    text        CHECK (length(recipient) <= 4000),
    created_at   timestamptz NOT NULL DEFAULT now(),
    key_added_at timestamptz,
    PRIMARY KEY (community_id, user_id),
    FOREIGN KEY (community_id, user_id) REFERENCES memberships (community_id, user_id) ON DELETE CASCADE
);

-- Main side: when the last complete copy was sent, and why the next one was not.
-- Backup side: when the last complete copy arrived.
ALTER TABLE backup_links
    ADD COLUMN copied_at    timestamptz,
    ADD COLUMN copy_problem text CHECK (copy_problem IN ('no_keys', 'unreachable', 'full', 'failed'));

-- Main side: what the backup already has. The digest never leaves this
-- server: with it, somebody could check a guess about a locked copy.
CREATE TABLE backup_sent (
    link_id bigint NOT NULL REFERENCES backup_links (id) ON DELETE CASCADE,
    name    text   NOT NULL,
    digest  bytea  NOT NULL,
    PRIMARY KEY (link_id, name)
);

-- Backup side: the received files. A replaced or withdrawn one stays for a
-- week, so that a mistake or a compromised main server cannot destroy a copy
-- at once.
CREATE TABLE backup_items (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    link_id     bigint      NOT NULL REFERENCES backup_links (id) ON DELETE CASCADE,
    name        text        NOT NULL CHECK (length(name) <= 100),
    blob_key    text        NOT NULL UNIQUE,
    size        bigint      NOT NULL,
    received_at timestamptz NOT NULL,
    replaced_at timestamptz
);
CREATE UNIQUE INDEX backup_items_current_idx ON backup_items (link_id, name) WHERE replaced_at IS NULL;
CREATE INDEX backup_items_replaced_idx ON backup_items (replaced_at) WHERE replaced_at IS NOT NULL;

-- +goose Down
DROP TABLE backup_items;
DROP TABLE backup_sent;
ALTER TABLE backup_links DROP COLUMN copy_problem, DROP COLUMN copied_at;
DROP TABLE rescuers;
