-- +goose Up
-- Why the instance admin banned somebody; they see it when they try to sign in.
ALTER TABLE users ADD COLUMN ban_reason text NOT NULL DEFAULT '' CHECK (length(ban_reason) <= 1000);
-- The offer accepted in the chat when the seller reserved. The seller may type
-- another price; the buyer is warned if it differs.
ALTER TABLE deals ADD COLUMN accepted_price numeric CHECK (accepted_price > 0);

-- +goose Down
ALTER TABLE deals DROP COLUMN accepted_price;
ALTER TABLE users DROP COLUMN ban_reason;
