-- What decides which Bookmarks the Evening Set offers, and what the reader
-- writes when one is finished (#312, ADR-0019). Karakeep is not changed by any
-- of it.

-- When a build first saw each Bookmark, under the marker '', and each
-- todoist:<id> marker in its note. A marker that comes later means the link was
-- saved again, which starts its 30 days and its skips over.
CREATE TABLE bookmark_sightings (
    bookmark_id TEXT        NOT NULL,
    marker      TEXT        NOT NULL,
    seen_at     TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (bookmark_id, marker)
);

-- When a Bookmark last Expired. It holds until the Bookmark is saved again.
CREATE TABLE bookmark_expiries (
    bookmark_id TEXT        PRIMARY KEY,
    expired_at  TIMESTAMPTZ NOT NULL
);

ALTER TABLE evening_set_items
    -- It had Expired, and goal_id, a new Goal, brought it back.
    ADD COLUMN brought_back BOOLEAN NOT NULL DEFAULT FALSE,
    -- What the reader will use from it, in their words. Its week is that of
    -- the evening; takeaway_at is when it arrived.
    ADD COLUMN takeaway     TEXT CHECK (takeaway <> ''),
    ADD COLUMN takeaway_at  TIMESTAMPTZ,
    ADD CHECK ((takeaway IS NULL) = (takeaway_at IS NULL));
