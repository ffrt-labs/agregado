-- Listings (#288, ADR-0018): a Listings Source's issue becomes Happenings,
-- never Articles. The issue row stays as the claim it is read under (kind
-- 'listings_issue', complete with no Summary or Score), as a Roundup's does
-- (000030): no Digest, no Story, no evidence, no page.
ALTER TABLE source_types
    DROP CONSTRAINT source_types_type_check,
    ADD CONSTRAINT source_types_type_check CHECK (type IN ('outlet', 'voice', 'roundup', 'listings'));
ALTER TABLE article_index
    DROP CONSTRAINT article_index_kind_check,
    ADD CONSTRAINT article_index_kind_check CHECK (kind IN ('article', 'roundup_issue', 'roundup_item', 'listings_issue'));

-- A Happening is dated (days: its one to three specific days), a run (first
-- to last day, no days) or date unclear (neither). Dates are Berlin's. url
-- is its own page, NULL for none. start_stated and end_stated say whether an
-- issue states that it opens on starts_on and that ends_on is its last day:
-- starts_on is otherwise the first day it is known to be on, and a run's
-- ends_on the last day it is listed for want of an end.
CREATE TABLE happenings (
    id           UUID      PRIMARY KEY DEFAULT gen_random_uuid(),
    title        TEXT      NOT NULL,
    description  TEXT      NOT NULL DEFAULT '',
    venue        TEXT      NOT NULL DEFAULT '',
    district     TEXT      NOT NULL DEFAULT '',
    url          TEXT,
    starts_on    DATE,
    ends_on      DATE,
    days         DATE[]    CHECK (cardinality(days) BETWEEN 1 AND 3),
    start_stated BOOLEAN   NOT NULL DEFAULT TRUE,
    end_stated   BOOLEAN   NOT NULL DEFAULT TRUE,
    start_time   TIME,
    created_at   TIMESTAMP NOT NULL DEFAULT NOW(),
    CHECK ((starts_on IS NULL) = (ends_on IS NULL)),
    CHECK (starts_on <= ends_on),
    CHECK (starts_on IS NOT NULL OR (days IS NULL AND start_time IS NULL))
);
CREATE INDEX idx_happenings_ends_on ON happenings(ends_on);

-- How each issue announced a Happening, apart from the Happening itself, so
-- that several announcing one can share it (#290): the original headline,
-- the words its dates were read from, the link that issue gave, and the
-- period the issue covers. The Source is the issue's.
CREATE TABLE happening_announcements (
    issue_id     UUID NOT NULL REFERENCES article_index(id) ON DELETE CASCADE,
    position     INT  NOT NULL,
    happening_id UUID NOT NULL REFERENCES happenings(id) ON DELETE CASCADE,
    headline     TEXT NOT NULL DEFAULT '',
    date_text    TEXT NOT NULL DEFAULT '',
    url          TEXT,
    period_start DATE NOT NULL,
    period_end   DATE NOT NULL,
    PRIMARY KEY (issue_id, position)
);
CREATE INDEX idx_happening_announcements_happening ON happening_announcements(happening_id);
