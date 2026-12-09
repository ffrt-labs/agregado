-- Threads (#257, CONTEXT.md: Thread): a Story can continue one earlier
-- Story. Only the newer Story points back, set once when it is first
-- written for an Edition; earlier Stories are never changed.
ALTER TABLE stories ADD COLUMN continues_story_id UUID REFERENCES stories(id) ON DELETE SET NULL;
ALTER TABLE stories ADD CONSTRAINT stories_continues_another CHECK (continues_story_id <> id);
CREATE INDEX stories_continues_idx ON stories (continues_story_id);

-- A Story's embedding: the mean of its member Articles' embeddings of one
-- model ("provider:model"), as article_embeddings. Only vectors of one
-- model are compared, so the column has no fixed dimension.
CREATE TABLE story_embeddings (
    story_id   UUID      NOT NULL REFERENCES stories(id) ON DELETE CASCADE,
    model      TEXT      NOT NULL,
    embedding  vector    NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    PRIMARY KEY (story_id, model)
);
CREATE INDEX story_embeddings_model_idx ON story_embeddings (model);

-- The continuation judge's answer per pair, so a pair is never judged twice.
CREATE TABLE continuation_verdicts (
    story_id         UUID      NOT NULL REFERENCES stories(id) ON DELETE CASCADE,
    earlier_story_id UUID      NOT NULL REFERENCES stories(id) ON DELETE CASCADE,
    continues        BOOLEAN   NOT NULL,
    created_at       TIMESTAMP NOT NULL DEFAULT NOW(),
    PRIMARY KEY (story_id, earlier_story_id)
);

-- Stories already in an Edition get their embedding now, so the first
-- Editions after this migration can find Threads among them.
INSERT INTO story_embeddings (story_id, model, embedding)
SELECT sa.story_id, e.model, AVG(e.embedding)
FROM story_articles sa
JOIN article_embeddings e ON e.article_index_id = sa.article_index_id
WHERE sa.story_id IN (SELECT story_id FROM edition_writeups)
GROUP BY sa.story_id, e.model;
