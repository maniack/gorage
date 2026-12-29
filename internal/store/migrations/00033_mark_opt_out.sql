-- +goose Up
-- The person objects to the "experienced member" mark: it is neither
-- calculated nor shown.
ALTER TABLE users ADD COLUMN mark_opt_out boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE users DROP COLUMN mark_opt_out;
