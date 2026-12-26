-- +goose Up
-- Exchange rates (DESIGN §9): one unit of base costs rate units of quote.
-- fetched_at is per row: a fallback provider may know fewer currencies, and
-- the ones it does not know keep their older rate and its age.
CREATE TABLE fx_rates (
    base       char(3)     NOT NULL CHECK (base ~ '^[A-Z]{3}$'),
    quote      char(3)     NOT NULL CHECK (quote ~ '^[A-Z]{3}$'),
    rate       numeric     NOT NULL CHECK (rate > 0),
    fetched_at timestamptz NOT NULL,
    PRIMARY KEY (base, quote)
);

-- +goose Down
DROP TABLE fx_rates;
