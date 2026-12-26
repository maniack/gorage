-- The preferred currency is chosen by the user at first sign-in, so it is
-- unknown until then (owner's decision, DESIGN §9).

-- +goose Up
ALTER TABLE users ALTER COLUMN preferred_currency DROP NOT NULL;

-- +goose Down
UPDATE users SET preferred_currency = 'USD' WHERE preferred_currency IS NULL;
ALTER TABLE users ALTER COLUMN preferred_currency SET NOT NULL;
