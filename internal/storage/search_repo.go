package storage

import (
	"context"

	"github.com/felipeafreitas/agregado/internal/pwa"
	"github.com/felipeafreitas/agregado/internal/search"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// SearchRepo reads past Editions for search and read state (#258). It
// reads only Agregado's own tables: Bookmarks live in the Bookmarker and
// are never searched (CONTEXT.md: "Retrieval is preserved, not built").
type SearchRepo struct{ db *DB }

func NewSearchRepo(db *DB) *SearchRepo { return &SearchRepo{db: db} }

// Read is which of ids, Article or Story ids, have a first Open
// (article_index.opened_at, stories.opened_at). Ids are compared as text,
// so an id that is not a uuid matches nothing rather than failing.
func (r *SearchRepo) Read(ctx context.Context, ids []string) (map[string]bool, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT id::text FROM article_index WHERE id::text = ANY($1::text[]) AND opened_at IS NOT NULL
		UNION
		SELECT id::text FROM stories WHERE id::text = ANY($1::text[]) AND opened_at IS NOT NULL`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// editionItems is every item of a persisted Edition, each once, at its
// newest Edition: id, whether it is a Story, date, and title, lede and
// Summary as the Edition showed them. Editions saved before Stories have
// only Articles (no "Kind"). Search covers only these: what reached the
// reader.
const editionItems = `
	items AS MATERIALIZED (
	    SELECT DISTINCT ON (item->>'ID', COALESCE(item->>'Kind', ''))
	           item->>'ID' AS id, COALESCE(item->>'Kind', '') = 'story' AS is_story, d.digest_date,
	           COALESCE(item->>'Title', '') AS title, COALESCE(item->>'Lede', '') AS lede,
	           COALESCE(item->>'Summary', '') AS summary
	    FROM digest_artifacts d
	    CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(d.selection) = 'array' THEN d.selection ELSE '[]'::jsonb END) item
	    WHERE item->>'ID' IS NOT NULL
	    ORDER BY item->>'ID', COALESCE(item->>'Kind', ''), d.digest_date DESC
	)`

// Semantic compares the query only with vectors of v.Model: the CTEs are
// materialized so no vector of another model (or dimension) meets the
// distance operator. A Story is as near as its own embedding or its nearest
// member Article's, so Stories from before Story embeddings are found too.
func (r *SearchRepo) Semantic(ctx context.Context, v stories.Vector, limit int) ([]search.Hit, error) {
	return r.hits(ctx, `
		WITH `+editionItems+`,
		story_vectors AS MATERIALIZED (
		    SELECT se.story_id::text AS id, se.embedding FROM story_embeddings se
		    WHERE se.model = $1 AND se.story_id::text IN (SELECT id FROM items WHERE is_story)
		    UNION ALL
		    SELECT sa.story_id::text, e.embedding
		    FROM story_articles sa JOIN article_embeddings e ON e.article_index_id = sa.article_index_id
		    WHERE e.model = $1 AND sa.story_id::text IN (SELECT id FROM items WHERE is_story)
		), article_vectors AS MATERIALIZED (
		    SELECT e.article_index_id::text AS id, e.embedding FROM article_embeddings e
		    WHERE e.model = $1 AND e.article_index_id::text IN (SELECT id FROM items WHERE NOT is_story)
		), near AS (
		    SELECT id, true AS is_story, MIN(embedding <=> $2::vector) AS distance FROM story_vectors GROUP BY id
		    UNION ALL
		    SELECT id, false, MIN(embedding <=> $2::vector) FROM article_vectors GROUP BY id
		)
		SELECT i.id, i.is_story, i.digest_date, i.title, i.lede, i.summary
		FROM near n JOIN items i ON i.id = n.id AND i.is_story = n.is_story
		ORDER BY n.distance, i.digest_date DESC
		LIMIT $3`, v.Model, vectorLiteral(v.Values), limit)
}

// Keyword is Postgres full-text search (indexes in 000034): Article titles
// and claims and the Edition's own headlines and ledes with the 'simple'
// configuration (content is multilingual), Write-ups with 'english'. A
// Story matches by its Write-ups and its member Articles.
// websearch_to_tsquery never fails on what the reader types.
func (r *SearchRepo) Keyword(ctx context.Context, query string, limit int) ([]search.Hit, error) {
	return r.hits(ctx, `
		WITH `+editionItems+`,
		q AS (SELECT websearch_to_tsquery('simple', $1) AS simple, websearch_to_tsquery('english', $1) AS english),
		matches AS (
		    SELECT a.id::text AS id, false AS is_story, ts_rank(article_search_vector(a.title, a.summary), q.simple) AS rank
		    FROM article_index a, q WHERE article_search_vector(a.title, a.summary) @@ q.simple
		    UNION ALL
		    SELECT sa.story_id::text, true, ts_rank(article_search_vector(a.title, a.summary), q.simple)
		    FROM article_index a JOIN story_articles sa ON sa.article_index_id = a.id, q
		    WHERE article_search_vector(a.title, a.summary) @@ q.simple
		    UNION ALL
		    SELECT w.story_id::text, true, ts_rank(writeup_search_vector(w.writeup), q.english)
		    FROM edition_writeups w, q WHERE writeup_search_vector(w.writeup) @@ q.english
		    UNION ALL
		    SELECT i.id, i.is_story, ts_rank(to_tsvector('simple', i.title || ' ' || i.lede), q.simple)
		    FROM items i, q WHERE to_tsvector('simple', i.title || ' ' || i.lede) @@ q.simple
		), ranked AS (
		    SELECT id, is_story, MAX(rank) AS rank FROM matches GROUP BY id, is_story
		)
		SELECT i.id, i.is_story, i.digest_date, i.title, i.lede, i.summary
		FROM ranked m JOIN items i ON i.id = m.id AND i.is_story = m.is_story
		ORDER BY m.rank DESC, i.digest_date DESC
		LIMIT $2`, query, limit)
}

func (r *SearchRepo) hits(ctx context.Context, sql string, args ...any) ([]search.Hit, error) {
	rows, err := r.db.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []search.Hit
	for rows.Next() {
		var h search.Hit
		var isStory bool
		if err := rows.Scan(&h.ID, &isStory, &h.Date, &h.Title, &h.Lede, &h.Summary); err != nil {
			return nil, err
		}
		h.Kind = search.KindArticle
		if isStory {
			h.Kind = search.KindStory
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

var (
	_ pwa.ReadState = (*SearchRepo)(nil)
	_ search.Store  = (*SearchRepo)(nil)
)
