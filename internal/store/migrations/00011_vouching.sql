-- +goose Up
-- Invite quota (DESIGN §2 "Vouching and invite quota"): off by default.
ALTER TABLE communities ADD COLUMN invite_quota boolean NOT NULL DEFAULT false;

-- When an active member was suspended: a violation for their voucher. Null
-- for pending requests that were rejected, and for suspensions made before
-- this migration (unknown, so they do not penalise anyone retroactively).
ALTER TABLE memberships ADD COLUMN suspended_at timestamptz;

-- Invitees across communities (trust card, quota penalty).
CREATE INDEX memberships_inviter_idx ON memberships (invited_by, joined_at) WHERE invited_by IS NOT NULL;

-- +goose Down
DROP INDEX memberships_inviter_idx;
ALTER TABLE memberships DROP COLUMN suspended_at;
ALTER TABLE communities DROP COLUMN invite_quota;
