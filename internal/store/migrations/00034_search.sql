-- +goose Up
-- With the "C" locale, usual for managed databases, Postgres folds the case of
-- ASCII only: "Диван" and "диван" were different words. The ICU collation does
-- not depend on the database's locale. "ё" is often typed as "е".
CREATE FUNCTION search_norm(t text) RETURNS text LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS
$$ SELECT translate(lower(t COLLATE "und-x-icu"), 'ё', 'е') $$;

ALTER TABLE listings DROP COLUMN search;
ALTER TABLE listings
    -- For parts of words.
    ADD COLUMN search_text text GENERATED ALWAYS AS (search_norm(title || ' ' || description)) STORED,
    -- As typed, and by Russian and English word forms.
    ADD COLUMN search tsvector GENERATED ALWAYS AS (
        to_tsvector('simple'::regconfig, search_norm(title || ' ' || description)) ||
        to_tsvector('russian'::regconfig, search_norm(title || ' ' || description)) ||
        to_tsvector('english'::regconfig, search_norm(title || ' ' || description))
    ) STORED;
CREATE INDEX listings_search_idx ON listings USING gin (search);

-- +goose Down
ALTER TABLE listings DROP COLUMN search, DROP COLUMN search_text;
ALTER TABLE listings ADD COLUMN search tsvector GENERATED ALWAYS AS (
    setweight(to_tsvector('simple'::regconfig, title), 'A') ||
    setweight(to_tsvector('russian'::regconfig, title), 'A') ||
    setweight(to_tsvector('simple'::regconfig, description), 'B') ||
    setweight(to_tsvector('russian'::regconfig, description), 'B')
) STORED;
CREATE INDEX listings_search_idx ON listings USING gin (search);
DROP FUNCTION search_norm(text);
