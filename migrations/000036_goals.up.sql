-- Goals (#310, ADR-0019): what the reader is learning or building now, each
-- with one line on why. An active Goal holds one of three slots and a Parked
-- one holds none, so the database itself never has a fourth active Goal.
-- activated_at is when it last became active, kept while Parked: a Goal made
-- active can bring back Expired Bookmarks that match it.
CREATE TABLE goals (
    id           BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title        TEXT        NOT NULL CHECK (title <> ''),
    why          TEXT        NOT NULL CHECK (why <> ''),
    active_slot  SMALLINT    UNIQUE CHECK (active_slot BETWEEN 1 AND 3),
    activated_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (active_slot IS NULL OR activated_at IS NOT NULL)
);
