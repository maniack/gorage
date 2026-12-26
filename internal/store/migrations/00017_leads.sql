-- +goose Up
-- Which server leads a community (FEDERATION §5). term counts the switches;
-- lead is the signed proof of the last one, passed on to other servers.
-- moved_to: another server leads now, and everything here is read-only.
ALTER TABLE communities
    ADD COLUMN term          bigint NOT NULL DEFAULT 0,
    ADD COLUMN lead          jsonb,
    ADD COLUMN lead_by_owner boolean NOT NULL DEFAULT false,
    ADD COLUMN moved_to      bytea REFERENCES servers (key),
    ADD COLUMN moved_at      timestamptz;

-- Backup side: 'leading' once the community was switched to this server (its
-- locked copies are still needed). Main side: 'moved'. A backup also notes
-- where a community it keeps has moved.
ALTER TABLE backup_links
    DROP CONSTRAINT backup_links_status_check,
    DROP CONSTRAINT backup_links_check,
    ADD CONSTRAINT backup_links_status_check CHECK (status IN ('requested', 'approved', 'offered', 'accepted', 'connected', 'disconnected', 'leading', 'moved')),
    ADD CONSTRAINT backup_links_side_community_check CHECK (CASE side WHEN 'main' THEN community_id IS NOT NULL ELSE (community_id IS NOT NULL) = (status = 'leading') END),
    ADD COLUMN term          bigint NOT NULL DEFAULT 0,
    ADD COLUMN lead          jsonb,
    ADD COLUMN lead_by_owner boolean NOT NULL DEFAULT false;
DROP INDEX backup_links_live_idx;
CREATE UNIQUE INDEX backup_links_live_idx ON backup_links (community_uid, server_key) WHERE status IN ('offered', 'accepted', 'connected', 'leading', 'moved');

-- Backup side: who is in a kept community, from its readable index.
CREATE TABLE kept_people (
    link_id    bigint  NOT NULL REFERENCES backup_links (id) ON DELETE CASCADE,
    tg_id      bigint  NOT NULL,
    person_uid uuid    NOT NULL,
    role       text    NOT NULL,
    status     text    NOT NULL,
    rescuer    boolean NOT NULL,
    PRIMARY KEY (link_id, tg_id)
);
CREATE INDEX kept_people_tg_idx ON kept_people (tg_id);

-- A switch that happened while this server was running: it waits for the
-- owner's consent here.
CREATE TABLE lead_claims (
    community_id bigint      PRIMARY KEY REFERENCES communities (id) ON DELETE CASCADE,
    server_key   bytea       NOT NULL REFERENCES servers (key),
    term         bigint      NOT NULL,
    lead         jsonb       NOT NULL,
    by_tg_id     bigint      NOT NULL,
    by_owner     boolean     NOT NULL,
    signed_at    timestamptz NOT NULL,
    refused_at   timestamptz
);

-- When this server was running: one row per uninterrupted period.
CREATE TABLE server_uptime (
    started_at timestamptz PRIMARY KEY,
    seen_at    timestamptz NOT NULL
);

-- Read-only is enforced here, so that no code path can miss it.
-- +goose StatementBegin
CREATE FUNCTION community_moved(cid bigint) RETURNS boolean LANGUAGE sql STABLE AS
$$ SELECT EXISTS (SELECT 1 FROM communities WHERE id = cid AND moved_to IS NOT NULL) $$;
-- +goose StatementEnd

-- A listing is frozen when every community it is in has moved.
-- +goose StatementBegin
CREATE FUNCTION listing_frozen(lid bigint) RETURNS boolean LANGUAGE sql STABLE AS
$$ SELECT coalesce((
       SELECT bool_and(c.moved_to IS NOT NULL)
       FROM listings l JOIN listing_communities lc ON lc.listing_id = l.id JOIN communities c ON c.id = lc.community_id
       WHERE l.id = lid AND l.visibility = 'communities'), false) $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION refuse_moved() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    moved boolean;
BEGIN
    CASE TG_TABLE_NAME
        WHEN 'communities' THEN moved := OLD.moved_to IS NOT NULL AND NEW.moved_to IS NOT DISTINCT FROM OLD.moved_to AND NEW.term = OLD.term;
        WHEN 'memberships', 'invites', 'listing_communities' THEN moved := community_moved(NEW.community_id);
        WHEN 'listings' THEN moved := listing_frozen(NEW.id);
        WHEN 'messages' THEN moved := (SELECT listing_frozen(c.listing_id) FROM conversations c WHERE c.id = NEW.conversation_id);
        WHEN 'reviews' THEN moved := (SELECT listing_frozen(d.listing_id) FROM deals d WHERE d.id = NEW.deal_id);
        ELSE moved := listing_frozen(NEW.listing_id); -- photos, conversations, deals, waitlist
    END CASE;
    IF moved THEN
        RAISE EXCEPTION 'the community has moved to another server' USING ERRCODE = 'GR001';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER refuse_moved BEFORE UPDATE ON communities FOR EACH ROW EXECUTE FUNCTION refuse_moved();
CREATE TRIGGER refuse_moved BEFORE INSERT OR UPDATE ON memberships FOR EACH ROW EXECUTE FUNCTION refuse_moved();
CREATE TRIGGER refuse_moved BEFORE INSERT ON invites FOR EACH ROW EXECUTE FUNCTION refuse_moved();
CREATE TRIGGER refuse_moved BEFORE INSERT ON listing_communities FOR EACH ROW EXECUTE FUNCTION refuse_moved();
CREATE TRIGGER refuse_moved BEFORE UPDATE ON listings FOR EACH ROW EXECUTE FUNCTION refuse_moved();
CREATE TRIGGER refuse_moved BEFORE INSERT OR UPDATE ON listing_photos FOR EACH ROW EXECUTE FUNCTION refuse_moved();
CREATE TRIGGER refuse_moved BEFORE INSERT ON conversations FOR EACH ROW EXECUTE FUNCTION refuse_moved();
CREATE TRIGGER refuse_moved BEFORE INSERT ON messages FOR EACH ROW EXECUTE FUNCTION refuse_moved(); -- not UPDATE: reading marks as read
CREATE TRIGGER refuse_moved BEFORE INSERT OR UPDATE ON deals FOR EACH ROW EXECUTE FUNCTION refuse_moved();
CREATE TRIGGER refuse_moved BEFORE INSERT ON reviews FOR EACH ROW EXECUTE FUNCTION refuse_moved();
CREATE TRIGGER refuse_moved BEFORE INSERT ON waitlist FOR EACH ROW EXECUTE FUNCTION refuse_moved();

-- +goose Down
-- Without these columns two servers would lead the same community again.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM communities WHERE term > 0) THEN
        RAISE EXCEPTION 'communities have moved between servers; this migration cannot be rolled back';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER refuse_moved ON communities;
DROP TRIGGER refuse_moved ON memberships;
DROP TRIGGER refuse_moved ON invites;
DROP TRIGGER refuse_moved ON listing_communities;
DROP TRIGGER refuse_moved ON listings;
DROP TRIGGER refuse_moved ON listing_photos;
DROP TRIGGER refuse_moved ON conversations;
DROP TRIGGER refuse_moved ON messages;
DROP TRIGGER refuse_moved ON deals;
DROP TRIGGER refuse_moved ON reviews;
DROP TRIGGER refuse_moved ON waitlist;
DROP FUNCTION refuse_moved();
DROP FUNCTION listing_frozen(bigint);
DROP FUNCTION community_moved(bigint);
DROP TABLE server_uptime;
DROP TABLE lead_claims;
DROP TABLE kept_people;
DROP INDEX backup_links_live_idx;
DELETE FROM backup_links WHERE status IN ('leading', 'moved');
ALTER TABLE backup_links
    DROP COLUMN lead_by_owner, DROP COLUMN lead, DROP COLUMN term,
    DROP CONSTRAINT backup_links_side_community_check,
    DROP CONSTRAINT backup_links_status_check,
    ADD CONSTRAINT backup_links_status_check CHECK (status IN ('requested', 'approved', 'offered', 'accepted', 'connected', 'disconnected')),
    ADD CONSTRAINT backup_links_check CHECK ((side = 'main') = (community_id IS NOT NULL));
CREATE UNIQUE INDEX backup_links_live_idx ON backup_links (community_uid, server_key) WHERE status IN ('offered', 'accepted', 'connected');
ALTER TABLE communities DROP COLUMN moved_at, DROP COLUMN moved_to, DROP COLUMN lead_by_owner, DROP COLUMN lead, DROP COLUMN term;
