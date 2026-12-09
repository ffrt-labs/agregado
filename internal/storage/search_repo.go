package storage

import (
	"context"
	"encoding/json"

	"github.com/felipeafreitas/agregado/internal/pwa"
	"github.com/felipeafreitas/agregado/internal/search"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/writeups"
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

// editionItems is everything that reached the reader in a persisted
// Edition, each once, at its newest Edition: every item of the Edition's
// selection, and every Story with a Write-up in that Edition, selected or
// not (its page is in the Edition). Columns: id, whether it is a Story,
// date, title, lede and Summary as the Edition showed them, and the
// Write-up of a Story the selection did not show (NULL otherwise), whose
// title and lede fromWriteUp fills. Editions saved before Stories have only
// Articles (no "Kind").
const editionItems = `
	items AS MATERIALIZED (
	    SELECT DISTINCT ON (id, is_story) id, is_story, digest_date, title, lede, summary, writeup
	    FROM (
	        SELECT item->>'ID' AS id, COALESCE(item->>'Kind', '') = 'story' AS is_story, d.digest_date,
	               COALESCE(item->>'Title', '') AS title, COALESCE(item->>'Lede', '') AS lede,
	               COALESCE(item->>'Summary', '') AS summary, NULL::jsonb AS writeup, 0 AS preference
	        FROM digest_artifacts d
	        CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(d.selection) = 'array' THEN d.selection ELSE '[]'::jsonb END) item
	        WHERE item->>'ID' IS NOT NULL
	        UNION ALL
	        SELECT w.story_id::text, true, w.digest_date, '', '', '', w.writeup, 1
	        FROM edition_writeups w JOIN digest_artifacts d ON d.digest_date = w.digest_date
	    ) shown
	    ORDER BY id, is_story, digest_date DESC, preference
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
		SELECT i.id, i.is_story, i.digest_date, i.title, i.lede, i.summary, i.writeup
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
		SELECT i.id, i.is_story, i.digest_date, i.title, i.lede, i.summary, i.writeup
		FROM ranked m JOIN items i ON i.id = m.id AND i.is_story = m.is_story
		ORDER BY m.rank DESC, i.digest_date DESC
		LIMIT $2`, query, limit)
}

func (r *SearchRepo) hits(ctx context.Context, sql string, args ...any) ([]search.Hit, error) {
	rows, err := r.db.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	var out []search.Hit
	writeUps := map[int][]byte{}
	var ids []string
	for rows.Next() {
		var h search.Hit
		var isStory bool
		var writeUp []byte
		if err := rows.Scan(&h.ID, &isStory, &h.Date, &h.Title, &h.Lede, &h.Summary, &writeUp); err != nil {
			rows.Close()
			return nil, err
		}
		h.Kind = search.KindArticle
		if isStory {
			h.Kind = search.KindStory
		}
		if writeUp != nil {
			writeUps[len(out)] = writeUp
			ids = append(ids, h.ID)
		}
		out = append(out, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(writeUps) == 0 {
		return out, nil
	}
	members, err := NewStoryRepo(r.db).members(ctx, r.db.pool, ids)
	if err != nil {
		return nil, err
	}
	for i, raw := range writeUps {
		fromWriteUp(&out[i], raw, members[out[i].ID])
	}
	return out, nil
}

// fromWriteUp gives a Story the selection did not show the line its page
// in the Edition shows: the headline of the Articles its Write-up froze and
// the Write-up's lede. A hit that has its Edition's line keeps it.
func fromWriteUp(h *search.Hit, raw []byte, members []stories.Member) {
	if h.Title != "" || raw == nil {
		return
	}
	var w writeups.WriteUp
	if err := json.Unmarshal(raw, &w); err != nil {
		return
	}
	frozen := map[string]bool{}
	for _, s := range w.Sources {
		frozen[s.ArticleID] = true
	}
	var shown []stories.Member
	for _, m := range members {
		if frozen[m.ArticleID] {
			shown = append(shown, m)
		}
	}
	h.Title, h.Lede = stories.Headline(shown).Title, w.Lede()
	if h.Title == "" && len(w.Sources) > 0 {
		h.Title = w.Sources[0].Title
	}
}

var (
	_ pwa.ReadState = (*SearchRepo)(nil)
	_ search.Store  = (*SearchRepo)(nil)
)
