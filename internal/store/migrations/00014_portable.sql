-- +goose Up
-- Ids that mean the same on every server (FEDERATION §7); the bigint ones
-- stay local. The defaults keep code that does not know the columns working.
ALTER TABLE users          ADD COLUMN uid uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;
ALTER TABLE communities    ADD COLUMN uid uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;
ALTER TABLE listings       ADD COLUMN uid uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;
ALTER TABLE listing_photos ADD COLUMN uid uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;
ALTER TABLE conversations  ADD COLUMN uid uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;
ALTER TABLE messages       ADD COLUMN uid uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;
ALTER TABLE deals          ADD COLUMN uid uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;
ALTER TABLE reports        ADD COLUMN uid uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;

-- NULL: somebody known here only as a side of a deal, without identity.
ALTER TABLE users ALTER COLUMN tg_id DROP NOT NULL;

-- The journal's hashes cover the community's numeric id, so a community that
-- came from another server keeps the one it had there. NULL: its own id.
ALTER TABLE communities ADD COLUMN journal_id bigint;

-- +goose Down
ALTER TABLE communities DROP COLUMN journal_id;
-- Fails while there are nameless users: deleting them would delete the deals
-- of the people who traded with them.
ALTER TABLE users ALTER COLUMN tg_id SET NOT NULL;
ALTER TABLE reports        DROP COLUMN uid;
ALTER TABLE deals          DROP COLUMN uid;
ALTER TABLE messages       DROP COLUMN uid;
ALTER TABLE conversations  DROP COLUMN uid;
ALTER TABLE listing_photos DROP COLUMN uid;
ALTER TABLE listings       DROP COLUMN uid;
ALTER TABLE communities    DROP COLUMN uid;
ALTER TABLE users          DROP COLUMN uid;
