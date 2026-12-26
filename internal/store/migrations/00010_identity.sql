-- Identity privacy (DESIGN §2): the Telegram photo URL becomes private, the
-- display name an editable in-app name, avatars opt-in copies.

-- +goose Up
ALTER TABLE users RENAME COLUMN avatar_url TO tg_photo_url;
ALTER TABLE users ADD COLUMN name_custom boolean NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN avatar_consent boolean NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN avatar_key text;
ALTER TABLE users ADD CONSTRAINT users_display_name_check CHECK (length(display_name) BETWEEN 1 AND 64);
-- Existing names came from Telegram: keep the first name and the initial of the second word.
UPDATE users SET display_name = split_part(display_name, ' ', 1)
    || CASE WHEN split_part(display_name, ' ', 2) <> '' THEN ' ' || left(split_part(display_name, ' ', 2), 1) || '.' ELSE '' END;

-- +goose Down
ALTER TABLE users DROP CONSTRAINT users_display_name_check;
ALTER TABLE users DROP COLUMN avatar_key;
ALTER TABLE users DROP COLUMN avatar_consent;
ALTER TABLE users DROP COLUMN name_custom;
ALTER TABLE users RENAME COLUMN tg_photo_url TO avatar_url;
