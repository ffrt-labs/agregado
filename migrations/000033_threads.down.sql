DROP TABLE IF EXISTS continuation_verdicts;
DROP TABLE IF EXISTS story_embeddings;
DROP INDEX IF EXISTS stories_continues_idx;
ALTER TABLE stories DROP CONSTRAINT IF EXISTS stories_continues_another;
ALTER TABLE stories DROP COLUMN IF EXISTS continues_story_id;
