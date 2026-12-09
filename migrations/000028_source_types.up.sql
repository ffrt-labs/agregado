-- Each Source's type, set in the PWA's Settings (#252, CONTEXT.md). A Source
-- is a Miniflux feed and source_id is its feed id, as article_index.source_id.
-- Not the legacy `sources` table (000001): its uuids are another identity
-- space. A Source with no row is untyped and judged as a Voice.
CREATE TABLE source_types (
    source_id  TEXT        PRIMARY KEY,
    type       VARCHAR(16) NOT NULL CHECK (type IN ('outlet', 'voice', 'roundup')),
    title      TEXT        NOT NULL DEFAULT '',
    updated_at TIMESTAMP   NOT NULL DEFAULT NOW()
);
