-- +goose Up
-- Main side: whether a backup may read a member's data (FEDERATION §4). A row
-- without an answer only counts the reminders; silence is not consent. It
-- goes with the membership, so whoever comes back is asked again.
CREATE TABLE backup_consents (
    link_id      bigint      NOT NULL REFERENCES backup_links (id) ON DELETE CASCADE,
    community_id bigint      NOT NULL,
    user_id      bigint      NOT NULL,
    allowed      boolean,
    answered_at  timestamptz,
    asked        integer     NOT NULL DEFAULT 0,
    asked_at     timestamptz,
    PRIMARY KEY (link_id, user_id),
    FOREIGN KEY (community_id, user_id) REFERENCES memberships (community_id, user_id) ON DELETE CASCADE,
    CHECK ((allowed IS NULL) = (answered_at IS NULL))
);

-- The bot of another server, so that its members-to-be can start it.
ALTER TABLE servers ADD COLUMN bot text CHECK (length(bot) <= 32);

-- Backup side: who allowed this server to read their data, as the main server
-- says; and when that data was added to the community after a switch.
ALTER TABLE kept_people ADD COLUMN allowed boolean NOT NULL DEFAULT false;
ALTER TABLE backup_links ADD COLUMN merged_at timestamptz;

-- +goose Down
ALTER TABLE backup_links DROP COLUMN merged_at;
ALTER TABLE kept_people DROP COLUMN allowed;
ALTER TABLE servers DROP COLUMN bot;
DROP TABLE backup_consents;
