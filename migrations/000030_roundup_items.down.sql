-- Items stay, as ordinary Articles. Issue rows are deleted: as Articles they
-- would be complete with no Score, which the Digest's candidate query cannot
-- read.
UPDATE article_index SET parent_id = NULL WHERE parent_id IS NOT NULL;
DELETE FROM article_index WHERE kind = 'roundup_issue';
DROP INDEX IF EXISTS idx_article_index_links_to;
DROP INDEX IF EXISTS idx_article_index_parent;
ALTER TABLE article_index
    DROP COLUMN links_to,
    DROP COLUMN position,
    DROP COLUMN parent_id,
    DROP COLUMN kind;
