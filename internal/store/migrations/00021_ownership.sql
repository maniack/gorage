-- +goose Up
-- Handing the owner's role over (DESIGN §2). A row without accepted_at is an
-- offer waiting for an answer; declined and withdrawn ones are deleted. The
-- accepted ones stay: a backup that has not heard of the change yet may still
-- take the previous owner for the owner (FEDERATION §5).
CREATE TABLE ownership_transfers (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    community_id bigint      NOT NULL REFERENCES communities (id) ON DELETE CASCADE,
    from_user_id bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    to_user_id   bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    offered_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    accepted_at  timestamptz,
    CHECK (from_user_id <> to_user_id)
);
CREATE UNIQUE INDEX ownership_transfers_offer_idx ON ownership_transfers (community_id) WHERE accepted_at IS NULL;
CREATE INDEX ownership_transfers_accepted_idx ON ownership_transfers (community_id, accepted_at) WHERE accepted_at IS NOT NULL;

-- Read-only after a move, like everything else in the community (00017).
-- +goose StatementBegin
CREATE FUNCTION refuse_moved_transfer() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF community_moved(NEW.community_id) THEN
        RAISE EXCEPTION 'the community has moved to another server' USING ERRCODE = 'GR001';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER refuse_moved BEFORE INSERT OR UPDATE ON ownership_transfers FOR EACH ROW EXECUTE FUNCTION refuse_moved_transfer();

-- +goose Down
DROP TABLE ownership_transfers;
DROP FUNCTION refuse_moved_transfer();
