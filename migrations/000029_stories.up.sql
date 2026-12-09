-- Stories (#253, ADR-0014): Articles that report one event, found by
-- embeddings and confirmed by a model. Needs the pgvector extension, so the
-- database image is a pgvector build (README: "Stories and pgvector").
-- CREATE EXTENSION vector needs a superuser or the database owner; the
-- official image's POSTGRES_USER is a superuser.
CREATE EXTENSION IF NOT EXISTS vector;

-- One embedding per Article, with the model that made it ("provider:model").
-- Vectors of different models are not comparable: matching compares only
-- vectors of one model, so the column has no fixed dimension and switching
-- the embedding model needs no migration, only a re-embed or a fresh space.
CREATE TABLE article_embeddings (
    article_index_id UUID      PRIMARY KEY REFERENCES article_index(id) ON DELETE CASCADE,
    model            TEXT      NOT NULL,
    embedding        vector    NOT NULL,
    created_at       TIMESTAMP NOT NULL DEFAULT NOW()
);
CREATE INDEX article_embeddings_model_idx ON article_embeddings (model);

-- The same-event judge's answer per pair, so a pair is never judged twice.
CREATE TABLE same_event_verdicts (
    article_a  UUID      NOT NULL REFERENCES article_index(id) ON DELETE CASCADE,
    article_b  UUID      NOT NULL REFERENCES article_index(id) ON DELETE CASCADE,
    same       BOOLEAN   NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    PRIMARY KEY (article_a, article_b),
    CHECK (article_a < article_b)
);

-- A Story holds its Articles, never their content. Coverage, tag, Score and
-- headline are derived from the members when read (internal/stories).
CREATE TABLE stories (
    id         UUID      PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    opened_at  TIMESTAMP
);

CREATE TABLE story_articles (
    story_id         UUID      NOT NULL REFERENCES stories(id) ON DELETE CASCADE,
    article_index_id UUID      NOT NULL UNIQUE REFERENCES article_index(id) ON DELETE CASCADE,
    added_at         TIMESTAMP NOT NULL DEFAULT NOW(),
    PRIMARY KEY (story_id, article_index_id)
);

-- A Story's one current Vote, as article_index_feedback is an Article's.
CREATE TABLE story_feedback (
    story_id   UUID       PRIMARY KEY REFERENCES stories(id) ON DELETE CASCADE,
    vote       VARCHAR(4) NOT NULL CHECK (vote IN ('up', 'down')),
    created_at TIMESTAMP  NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP  NOT NULL DEFAULT NOW()
);

-- Reader settings set in the PWA, one JSON value per key, e.g.
-- story_min_coverage. A missing key takes the default in code.
CREATE TABLE settings (
    key        TEXT      PRIMARY KEY,
    value      JSONB     NOT NULL,
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);
