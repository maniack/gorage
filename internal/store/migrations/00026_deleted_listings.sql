-- +goose Up
-- A deleted listing whose row must stay: it has deals, which are the other
-- side's too, or moderators hid it, which counts as a violation. Only the
-- title is left of its content, and nobody can open it (visibility.go).
ALTER TABLE listings ADD COLUMN deleted_at timestamptz;

-- +goose Down
-- Without the column these would be ordinary listings again.
UPDATE listings SET status = 'archived' WHERE deleted_at IS NOT NULL;
ALTER TABLE listings DROP COLUMN deleted_at;
