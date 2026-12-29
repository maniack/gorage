-- +goose Up
ALTER TABLE deals
    -- The buyer shows it when they have the item; the seller enters it, and the
    -- hand-over is confirmed for both. NULL: confirm by the buttons.
    ADD COLUMN handover_code     text CHECK (handover_code ~ '^[0-9]{6}$'),
    ADD COLUMN handover_attempts integer NOT NULL DEFAULT 0, -- wrong ones
    ADD COLUMN met               boolean NOT NULL DEFAULT false; -- completed by the code

-- +goose Down
ALTER TABLE deals DROP COLUMN met, DROP COLUMN handover_attempts, DROP COLUMN handover_code;
