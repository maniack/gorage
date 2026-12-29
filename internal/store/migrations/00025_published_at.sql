-- +goose Up
-- When a listing was first published; NULL for a draft that never was.
ALTER TABLE listings ADD COLUMN published_at timestamptz;
-- Earlier listings: bumped_at is the last publication, so the first was no
-- later than that, nor than the first change of a published price. Drafts stay
-- unknown until they are published. Communities that moved away are read-only
-- (00017); their listings get the date too.
ALTER TABLE listings DISABLE TRIGGER refuse_moved;
UPDATE listings l SET published_at = least(l.bumped_at,
    (SELECT min(h.replaced_at) FROM listing_price_history h WHERE h.listing_id = l.id AND h.shown))
WHERE l.status <> 'draft';
ALTER TABLE listings ENABLE TRIGGER refuse_moved;

-- +goose Down
ALTER TABLE listings DROP COLUMN published_at;
