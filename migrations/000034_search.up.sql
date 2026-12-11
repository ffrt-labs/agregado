-- Search over past Editions (#258, CONTEXT.md: "Retrieval is preserved, not
-- built"): keyword search over Article titles and claims and over Write-ups.
-- Semantic search reuses article_embeddings and story_embeddings. Bookmarks
-- are never indexed: they live in the Bookmarker, not here.

-- An Article's searchable text: its title and its Summary's claims, without
-- the claims JSON's keys and kind. Content is multilingual, so the 'simple'
-- configuration: no stemming, no stop words of one language.
CREATE FUNCTION article_search_vector(title TEXT, summary TEXT) RETURNS tsvector
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT to_tsvector('simple'::regconfig,
        COALESCE(title, '') || ' ' ||
        regexp_replace(COALESCE(summary, ''), '"(kind|claims)"\s*:\s*("[a-z_]*")?', ' ', 'g'))
$$;

-- A Write-up's searchable text: every string in it (summary, highlights,
-- quote, timeline, its frozen Sources' titles). Write-ups are English.
CREATE FUNCTION writeup_search_vector(writeup JSONB) RETURNS tsvector
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT jsonb_to_tsvector('english'::regconfig, writeup, '["string"]')
$$;

CREATE INDEX article_index_search_idx ON article_index USING GIN (article_search_vector(title, summary));
CREATE INDEX edition_writeups_search_idx ON edition_writeups USING GIN (writeup_search_vector(writeup));
