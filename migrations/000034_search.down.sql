DROP INDEX IF EXISTS edition_writeups_search_idx;
DROP INDEX IF EXISTS article_index_search_idx;
DROP FUNCTION IF EXISTS writeup_search_vector(JSONB);
DROP FUNCTION IF EXISTS article_search_vector(TEXT, TEXT);
