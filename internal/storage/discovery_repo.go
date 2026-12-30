package storage

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// DiscoveryRepo finds the Evening Set's Discoveries among the Articles the
// Digests passed over (#315), and keeps those offered out of later Digests. It
// writes nothing.
type DiscoveryRepo struct{ db *DB }

func NewDiscoveryRepo(db *DB) *DiscoveryRepo { return &DiscoveryRepo{db: db} }

var (
	_ eveningset.PassedOverArticles = (*DiscoveryRepo)(nil)
	_ digestartifact.Exclusions     = (*DiscoveryRepo)(nil)
)

// pageKey is one page's name in SQL, whatever the link's scheme and trailing
// slash; linkKey makes the same of a link in Go.
func pageKey(link string) string {
	return `rtrim(regexp_replace(` + link + `, '^https?://', ''), '/')`
}

func linkKey(link string) string {
	_, key, _ := strings.Cut(stories.NormalizeLink(link), "://")
	return strings.TrimRight(key, "/")
}

// passedOver has the CTE pool: the Articles eveningset.PassedOverArticles
// answers with. $1 is the age allowed in seconds, $2 the lowest Score and $3
// the keys of the pages to leave out.
//
// The Digest's next window starts where the latest one ended, so what was
// enriched before that is no Digest's any more. A Story is the exception: it
// comes back whole when one of its Articles is new, so what is in one is left
// out, whether the Story was shown or not. A Roundup's item without a link has
// no page of its own to read.
var passedOver = `
	shown AS MATERIALIZED (
	    SELECT item->>'ID' AS id, ` + pageKey(`item->>'CanonicalURL'`) + ` AS page
	    FROM digest_artifacts d
	    CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(d.selection) = 'array' THEN d.selection ELSE '[]'::jsonb END) item
	), candidates AS MATERIALIZED (
	    SELECT a.id, a.title, COALESCE(a.links_to, a.canonical_url) AS url, a.kind, a.score, a.tags, a.enriched_at,
	           COALESCE(NULLIF(st.title, ''), a.author, '') AS source
	    FROM article_index a LEFT JOIN source_types st ON st.source_id = a.source_id
	    WHERE a.processing_status = 'complete' AND a.kind IN ` + articleKinds + `
	      AND (a.kind <> 'roundup_item' OR a.links_to IS NOT NULL)
	      AND a.score >= $2 AND NOT a.skipped AND a.opened_at IS NULL
	      AND a.enriched_at >= LOCALTIMESTAMP - make_interval(secs => $1)
	      AND a.enriched_at < (SELECT MAX(COALESCE(window_end, created_at)) FROM digest_artifacts)
	      AND NOT EXISTS (SELECT 1 FROM article_index_feedback f WHERE f.article_index_id = a.id)
	      AND NOT EXISTS (SELECT 1 FROM story_articles sa WHERE sa.article_index_id = a.id)
	), pool AS MATERIALIZED (
	    SELECT c.* FROM candidates c
	    WHERE c.url ~ '^https?://' AND ` + pageKey(`c.url`) + ` <> ALL($3::text[])
	      AND NOT EXISTS (SELECT 1 FROM shown s WHERE s.id = c.id::text OR s.page = ` + pageKey(`c.url`) + `)
	      AND NOT ` + offeredAsDiscovery(`c.id`, `c.url`) + `
	)`

// offeredAsDiscovery is whether an Article, or its page from another Source,
// was a Discovery already.
func offeredAsDiscovery(id, url string) string {
	return `EXISTS (SELECT 1 FROM evening_set_items i WHERE i.kind = 'discovery'
	          AND (i.ref = ` + id + `::text OR i.url <> '' AND ` + pageKey(`i.url`) + ` = ` + pageKey(url) + `))`
}

// LeftOut are the Articles offered as a Discovery already, or whose page was.
func (r *DiscoveryRepo) LeftOut(ctx context.Context, articles []digestartifact.Article) ([]string, error) {
	ids, links := make([]string, len(articles)), make([]string, len(articles))
	for i, a := range articles {
		ids[i], links[i] = a.ID, a.CanonicalURL
	}
	rows, err := r.db.pool.Query(ctx, `SELECT a.id FROM unnest($1::text[], $2::text[]) a(id, url) WHERE `+offeredAsDiscovery(`a.id`, `a.url`), ids, links)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *DiscoveryRepo) Fitting(ctx context.Context, goal eveningset.Vector, exclude []string) (eveningset.PassedOver, bool, error) {
	// The CTE is materialized so that no vector of another model, and so of
	// another length, meets the distance operator.
	return r.first(ctx, eveningset.FittingMinScore, exclude, `, same_model AS MATERIALIZED (
		    SELECT p.*, e.embedding FROM pool p JOIN article_embeddings e ON e.article_index_id = p.id WHERE e.model = $4
		), near AS (
		    SELECT *, embedding <=> $5::vector AS distance FROM same_model
		)
		SELECT id, title, url, source, distance FROM near WHERE distance <= $6
		ORDER BY distance, enriched_at DESC, id LIMIT 1`,
		goal.Model, vectorLiteral(goal.Values), eveningset.MaxGoalDistance)
}

func (r *DiscoveryRepo) Surprise(ctx context.Context, exclude []string) (eveningset.PassedOver, bool, error) {
	// A Story counts once for each topic its Articles have, however many they are.
	return r.first(ctx, eveningset.SurpriseMinScore, exclude, `, liked AS (
		    SELECT a.id, t.tag
		    FROM article_index a
		    LEFT JOIN article_index_feedback f ON f.article_index_id = a.id
		    CROSS JOIN LATERAL jsonb_array_elements_text(a.tags) t(tag)
		    WHERE a.kind IN `+articleKinds+` AND f.vote IS DISTINCT FROM 'down'
		      AND GREATEST(a.opened_at, f.updated_at) >= LOCALTIMESTAMP - make_interval(secs => $4)
		    UNION
		    SELECT s.id, t.tag
		    FROM stories s
		    LEFT JOIN story_votes f ON f.story_id = s.id
		    JOIN story_articles sa ON sa.story_id = s.id
		    JOIN article_index a ON a.id = sa.article_index_id
		    CROSS JOIN LATERAL jsonb_array_elements_text(a.tags) t(tag)
		    WHERE f.vote IS DISTINCT FROM 'down'
		      AND GREATEST(s.opened_at, f.updated_at) >= LOCALTIMESTAMP - make_interval(secs => $4)
		), usual AS (
		    SELECT tag FROM (SELECT tag, RANK() OVER (ORDER BY COUNT(*) DESC) AS place FROM liked GROUP BY tag) ranked
		    WHERE place <= $5
		)
		SELECT id, title, url, source, 0::float8 FROM pool p
		WHERE kind = 'roundup_item' AND jsonb_array_length(tags) > 0 AND EXISTS (SELECT 1 FROM usual)
		  AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements_text(p.tags) t(tag) JOIN usual USING (tag))
		ORDER BY score DESC, enriched_at DESC, id LIMIT 1`,
		eveningset.UsualTopicsWindow.Seconds(), eveningset.UsualTopics)
}

// first runs a query on the pool that gives one Article or none.
func (r *DiscoveryRepo) first(ctx context.Context, minScore int, exclude []string, sql string, args ...any) (eveningset.PassedOver, bool, error) {
	pages, err := r.offeredBookmarks(ctx)
	if err != nil {
		return eveningset.PassedOver{}, false, err
	}
	for _, link := range exclude {
		if key := linkKey(link); key != "" {
			pages = append(pages, key)
		}
	}
	args = append([]any{eveningset.DiscoveryWindow.Seconds(), minScore, pages}, args...)
	var a eveningset.PassedOver
	err = r.db.pool.QueryRow(ctx, `WITH `+passedOver+sql, args...).Scan(&a.ID, &a.Title, &a.URL, &a.Source, &a.Distance)
	if errors.Is(err, pgx.ErrNoRows) {
		return eveningset.PassedOver{}, false, nil
	}
	return a, err == nil, err
}

// offeredBookmarks are the pages of the Bookmarks in every Evening Set so
// far, those archived since included. Their links are as they were saved,
// tracking and all, so Go normalizes them.
func (r *DiscoveryRepo) offeredBookmarks(ctx context.Context) ([]string, error) {
	rows, err := r.db.pool.Query(ctx, `SELECT DISTINCT url FROM evening_set_items WHERE kind = 'bookmark' AND url <> ''`)
	if err != nil {
		return nil, err
	}
	links, err := pgx.CollectRows(rows, pgx.RowTo[string])
	pages := make([]string, len(links))
	for i, link := range links {
		pages[i] = linkKey(link)
	}
	return pages, err
}
