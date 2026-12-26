-- +goose Up
CREATE TABLE listing_photos (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    listing_id bigint      NOT NULL REFERENCES listings (id) ON DELETE CASCADE,
    position   integer     NOT NULL CHECK (position BETWEEN 0 AND 9),
    -- Prefix of the stored files: <blob_key>/thumb.jpg and <blob_key>/full.jpg.
    blob_key   text        NOT NULL UNIQUE,
    width      integer     NOT NULL CHECK (width > 0),
    height     integer     NOT NULL CHECK (height > 0),
    -- Anti-fraud data for moderators (owner's decision): a perceptual hash to
    -- find the same picture posted again, and harmless EXIF facts. GPS is
    -- never read or stored.
    phash      bigint      NOT NULL,
    had_exif   boolean     NOT NULL DEFAULT false,
    camera     text CHECK (length(camera) <= 64),
    -- EXIF DateTimeOriginal is camera wall-clock time without a zone, so it
    -- is not an instant and deliberately not timestamptz.
    taken_at   timestamp,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- Deferred so a reorder can swap positions inside one transaction.
    CONSTRAINT listing_photos_position_key UNIQUE (listing_id, position) DEFERRABLE INITIALLY DEFERRED
);

CREATE INDEX listing_photos_phash_idx ON listing_photos (phash);

-- +goose Down
DROP TABLE listing_photos;
