-- Write-ups (#256, CONTEXT.md: Write-up, Edition): one per Story per
-- Edition date, written when that date's Digest is built and never updated
-- (rows are only inserted, ON CONFLICT DO NOTHING). The JSON holds the
-- cited summary, the optional sections and the Story's member Articles
-- frozen for this Edition (titles and links only). It holds no Article
-- content: content is read at build time and dropped (ADR-0006).
-- A Write-up is saved as soon as it is written, before the digest_artifacts
-- row, so a retried build resumes; one saved for a date whose Digest was
-- empty is reused if that date is built again.
CREATE TABLE edition_writeups (
    digest_date DATE      NOT NULL,
    story_id    UUID      NOT NULL REFERENCES stories(id) ON DELETE CASCADE,
    writeup     JSONB     NOT NULL,
    created_at  TIMESTAMP NOT NULL DEFAULT NOW(),
    PRIMARY KEY (digest_date, story_id)
);
CREATE INDEX edition_writeups_story_idx ON edition_writeups (story_id, digest_date DESC);
