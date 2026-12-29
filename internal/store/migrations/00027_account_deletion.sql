-- +goose Up
-- When the account is to be erased, as its owner asked; it is hidden until then.
ALTER TABLE users ADD COLUMN delete_at timestamptz;
CREATE INDEX users_delete_at_idx ON users (delete_at) WHERE delete_at IS NOT NULL;

-- The author has erased their account, and the text with it.
ALTER TABLE messages
    ADD COLUMN erased_at timestamptz,
    DROP CONSTRAINT messages_check,
    ADD CONSTRAINT messages_content_check CHECK (body <> '' OR offer_amount IS NOT NULL OR erased_at IS NOT NULL);

-- Erased people who were banned on the server (community_id NULL) or suspended
-- in a community. HMAC-SHA256 of the Telegram id: ids are few enough to try
-- them all against a plain hash.
CREATE TABLE erased_bans (
    hash         bytea       NOT NULL CHECK (octet_length(hash) = 32),
    community_id bigint      REFERENCES communities (id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL,
    UNIQUE NULLS NOT DISTINCT (hash, community_id)
);
CREATE TABLE erased_bans_key (
    id  boolean PRIMARY KEY DEFAULT true CHECK (id),
    key bytea   NOT NULL
);
INSERT INTO erased_bans_key (key) VALUES (decode(replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', ''), 'hex'));

-- A community that moved away is read-only (00017), but people can still
-- have their data erased here.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_moved() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    moved boolean;
BEGIN
    IF current_setting('gorage.erasing', true) = 'on' THEN
        RETURN NEW;
    END IF;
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

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_moved() RETURNS trigger LANGUAGE plpgsql AS $$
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
DROP TABLE erased_bans_key;
DROP TABLE erased_bans;
DELETE FROM messages WHERE body = '' AND offer_amount IS NULL;
ALTER TABLE messages
    DROP CONSTRAINT messages_content_check,
    ADD CONSTRAINT messages_check CHECK (body <> '' OR offer_amount IS NOT NULL),
    DROP COLUMN erased_at;
ALTER TABLE users DROP COLUMN delete_at;
