-- +goose Up
-- Which invite brought a member in (DESIGN §2): the tree groups people by it.
-- The code lets its holder join, so the tree shows this number instead. It is
-- random and not derived from the code.
ALTER TABLE invites ADD COLUMN uid text NOT NULL UNIQUE
    DEFAULT upper(substr(replace(gen_random_uuid()::text, '-', ''), 1, 10));

ALTER TABLE memberships ADD COLUMN invite_uid text REFERENCES invites (uid) ON DELETE SET NULL;
CREATE INDEX memberships_invite_uid_idx ON memberships (invite_uid) WHERE invite_uid IS NOT NULL;

-- Members who joined earlier: only where a single invite of their inviter was
-- usable at that moment. A guess would put people under the wrong invite.
-- Communities that moved away are read-only (00017).
UPDATE memberships m SET invite_uid = only_one.uid
FROM (
    SELECT j.community_id, j.user_id, min(i.uid) AS uid
    FROM memberships j
    JOIN communities c ON c.id = j.community_id AND c.moved_to IS NULL
    JOIN invites i ON i.community_id = j.community_id AND i.created_by = j.invited_by AND i.uses > 0
        AND j.joined_at >= i.created_at AND j.joined_at < i.expires_at
        AND (i.revoked_at IS NULL OR j.joined_at <= i.revoked_at)
    GROUP BY j.community_id, j.user_id
    HAVING count(*) = 1
) only_one
WHERE m.community_id = only_one.community_id AND m.user_id = only_one.user_id;

-- +goose Down
ALTER TABLE memberships DROP COLUMN invite_uid;
ALTER TABLE invites DROP COLUMN uid;
