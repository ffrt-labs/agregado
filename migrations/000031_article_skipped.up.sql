-- Skipped (#255): the Article matches a topic the reader skips in
-- PREFERENCES.md. preference_score returns it with the Score. Rows enriched
-- before this read false; they are not rescored (that would spend neurons).
ALTER TABLE article_index ADD COLUMN skipped BOOLEAN NOT NULL DEFAULT false;
