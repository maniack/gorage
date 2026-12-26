-- +goose Up
CREATE TABLE communities (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug          text        NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(slug) BETWEEN 3 AND 40),
    title         text        NOT NULL CHECK (length(title) BETWEEN 1 AND 100),
    description   text        NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    invite_policy text        NOT NULL DEFAULT 'members' CHECK (invite_policy IN ('members', 'moderators', 'approval')),
    created_by    bigint      NOT NULL REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE memberships (
    community_id bigint      NOT NULL REFERENCES communities (id) ON DELETE CASCADE,
    user_id      bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role         text        NOT NULL DEFAULT 'member' CHECK (role IN ('member', 'moderator', 'owner')),
    status       text        NOT NULL DEFAULT 'active' CHECK (status IN ('pending', 'active', 'suspended')),
    -- Edges of the invitation tree; NULL for the owner (the root).
    invited_by   bigint      REFERENCES users (id) ON DELETE SET NULL,
    joined_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (community_id, user_id)
);

CREATE INDEX memberships_user_id_idx ON memberships (user_id);
-- Walking the tree downwards (cascade suspension).
CREATE INDEX memberships_invited_by_idx ON memberships (community_id, invited_by);

CREATE TABLE invites (
    code         text        PRIMARY KEY,
    community_id bigint      NOT NULL REFERENCES communities (id) ON DELETE CASCADE,
    created_by   bigint      NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    max_uses     integer     NOT NULL CHECK (max_uses BETWEEN 1 AND 1000),
    uses         integer     NOT NULL DEFAULT 0 CHECK (uses >= 0 AND uses <= max_uses),
    revoked_at   timestamptz
);

CREATE INDEX invites_community_id_idx ON invites (community_id, created_at DESC);

-- +goose Down
DROP TABLE invites;
DROP TABLE memberships;
DROP TABLE communities;
