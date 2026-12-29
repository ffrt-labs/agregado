-- Evening Sets (#311, ADR-0019): what each evening offered and what was done
-- with it. evening is Berlin's date, until 04:00 the next morning. A set is
-- written once; afterwards only its *_at columns change. The readable copies
-- stay in Karakeep.
CREATE TABLE evening_sets (
    evening   DATE        PRIMARY KEY,
    built_at  TIMESTAMPTZ NOT NULL,
    -- The first time the page showed it: the evenings opened are counted by it.
    opened_at TIMESTAMPTZ
);

CREATE TABLE evening_set_items (
    evening            DATE        NOT NULL REFERENCES evening_sets (evening) ON DELETE CASCADE,
    position           SMALLINT    NOT NULL CHECK (position BETWEEN 1 AND 5),
    kind               TEXT        NOT NULL CHECK (kind IN ('bookmark', 'discovery')),
    -- The Bookmark's ID in Karakeep, or the Article's in article_index.
    ref                TEXT        NOT NULL CHECK (ref <> ''),
    title              TEXT        NOT NULL,
    url                TEXT        NOT NULL,
    why                TEXT        NOT NULL,
    -- The Goal it matched and that Goal's text then. No foreign key: a Goal
    -- can be removed, and the set stays as it was.
    goal_id            BIGINT      NOT NULL,
    goal               TEXT        NOT NULL,
    minutes            INT         NOT NULL CHECK (minutes >= 0),
    skipped_at         TIMESTAMPTZ,
    done_at            TIMESTAMPTZ,
    -- When a Bookmark that is Done was archived in Karakeep; NULL until then.
    archived_at        TIMESTAMPTZ,
    original_opened_at TIMESTAMPTZ,
    PRIMARY KEY (evening, position),
    UNIQUE (evening, kind, ref),
    CHECK (done_at IS NULL OR skipped_at IS NULL)
);
CREATE INDEX idx_evening_set_items_ref ON evening_set_items (kind, ref);

-- When the Evening Set was launched, once and for all.
CREATE TABLE evening_set_launch (
    only_row    BOOLEAN     PRIMARY KEY DEFAULT TRUE CHECK (only_row),
    launched_at TIMESTAMPTZ NOT NULL
);

-- Which Goal a Bookmark matches, asked of a model once per version of the
-- active Goals (goals.List.Version). goal_id is 0 for none, and NULL until
-- there is an answer; it is then not asked about again before retry_at.
-- failures are those of its own, not of an outage.
CREATE TABLE bookmark_goal_matches (
    goals_version TEXT        NOT NULL,
    bookmark_id   TEXT        NOT NULL,
    goal_id       BIGINT,
    -- When it was answered, or else last asked about.
    asked_at      TIMESTAMPTZ NOT NULL,
    retry_at      TIMESTAMPTZ,
    failures      INT         NOT NULL DEFAULT 0 CHECK (failures >= 0),
    PRIMARY KEY (goals_version, bookmark_id),
    CHECK ((goal_id IS NULL) = (retry_at IS NOT NULL))
);

-- How many matching calls each UTC day made, as Workers AI counts its free
-- allowance, which the Digest needs first.
CREATE TABLE goal_match_calls (
    day   DATE PRIMARY KEY,
    calls INT  NOT NULL CHECK (calls >= 0)
);
