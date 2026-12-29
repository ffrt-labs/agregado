package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/pwa"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// StoryRepo keeps embeddings, same-event verdicts, Stories and their Opens
// and Votes (000029). Coverage, tag and Score are derived in
// internal/stories, never stored.
type StoryRepo struct{ db *DB }

func NewStoryRepo(db *DB) *StoryRepo { return &StoryRepo{db: db} }

// storyLockKey serializes Story assignment: n8n can enrich two Articles of
// one event at once, and both must land in one Story.
const storyLockKey = 253

// vectorLiteral is pgvector's text form, cast with ::vector in SQL. pgx has
// no vector type, and this avoids a dependency for one column.
func vectorLiteral(v []float32) string {
	parts := make([]string, len(v))
	for i, x := range v {
		parts[i] = strconv.FormatFloat(float64(x), 'g', -1, 32)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func (r *StoryRepo) SourceType(ctx context.Context, sourceID string) (sources.Type, error) {
	if sourceID == "" {
		return "", nil
	}
	var typ string
	err := r.db.pool.QueryRow(ctx, `SELECT type FROM source_types WHERE source_id = $1`, sourceID).Scan(&typ)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return sources.Type(typ), err
}

func (r *StoryRepo) SaveEmbedding(ctx context.Context, articleID string, v stories.Vector) error {
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO article_embeddings (article_index_id, model, embedding) VALUES ($1, $2, $3::vector)
		ON CONFLICT (article_index_id) DO UPDATE SET model = EXCLUDED.model, embedding = EXCLUDED.embedding, created_at = NOW()`,
		articleID, v.Model, vectorLiteral(v.Values))
	return err
}

// Neighbours compares only embeddings of v's model: the CTE is materialized
// so no row of another model (another dimension) ever meets the distance
// operator.
func (r *StoryRepo) Neighbours(ctx context.Context, articleID string, v stories.Vector, q stories.NeighbourQuery) ([]stories.Candidate, error) {
	rows, err := r.db.pool.Query(ctx, `
		WITH same_model AS MATERIALIZED (
		    SELECT article_index_id, embedding FROM article_embeddings WHERE model = $2 AND article_index_id <> $1
		), near AS (
		    SELECT e.article_index_id, e.embedding <=> $3::vector AS distance
		    FROM same_model e
		    JOIN article_index a ON a.id = e.article_index_id
		    JOIN source_types st ON st.source_id = a.source_id AND st.type IN ('outlet', 'roundup')
		    WHERE a.processing_status = 'complete' AND a.enriched_at >= LOCALTIMESTAMP - make_interval(secs => $4)
		)
		SELECT `+memberColumns+`, near.distance
		FROM near
		JOIN article_index a ON a.id = near.article_index_id
		LEFT JOIN source_types st ON st.source_id = a.source_id
		WHERE near.distance <= $5
		ORDER BY near.distance
		LIMIT $6`,
		articleID, v.Model, vectorLiteral(v.Values), q.Lookback.Seconds(), q.MaxDistance, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stories.Candidate
	for rows.Next() {
		var c stories.Candidate
		if err := scanMember(rows, &c.Member, &c.Distance); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Linked finds the Article a Roundup item links to (#254): complete, not a
// issue, from an Outlet or a Roundup, its canonical URL one of links.
func (r *StoryRepo) Linked(ctx context.Context, articleID string, links []string) (stories.Member, bool, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT `+memberColumns+`
		FROM article_index a
		JOIN source_types st ON st.source_id = a.source_id AND st.type IN ('outlet', 'roundup')
		WHERE a.canonical_url = ANY($2::text[]) AND a.id <> $1
		  AND a.processing_status = 'complete' AND a.kind IN `+articleKinds+`
		ORDER BY a.enriched_at
		LIMIT 1`, articleID, links)
	if err != nil {
		return stories.Member{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return stories.Member{}, false, rows.Err()
	}
	var m stories.Member
	if err := scanMember(rows, &m); err != nil {
		return stories.Member{}, false, err
	}
	return m, true, nil
}

// LinkingItems are the completed Roundup items, other than articleID, whose
// link is one of urls and that are in no Story yet.
func (r *StoryRepo) LinkingItems(ctx context.Context, articleID string, urls []string) ([]stories.Member, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT `+memberColumns+`
		FROM article_index a
		JOIN source_types st ON st.source_id = a.source_id AND st.type = 'roundup'
		WHERE a.links_to = ANY($2::text[]) AND a.id <> $1
		  AND a.processing_status = 'complete' AND a.kind IN `+articleKinds+`
		  AND NOT EXISTS (SELECT 1 FROM story_articles sa WHERE sa.article_index_id = a.id)
		ORDER BY a.enriched_at`, articleID, urls)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stories.Member
	for rows.Next() {
		var m stories.Member
		if err := scanMember(rows, &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// StoryOf is the Story articleID is in, with its members in joining order.
func (r *StoryRepo) StoryOf(ctx context.Context, articleID string) (string, []stories.Member, error) {
	var id string
	err := r.db.pool.QueryRow(ctx, `SELECT story_id FROM story_articles WHERE article_index_id = $1`, articleID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	members, err := r.members(ctx, r.db.pool, []string{id})
	return id, members[id], err
}

func (r *StoryRepo) Verdict(ctx context.Context, a, b string) (bool, bool, error) {
	var same bool
	err := r.db.pool.QueryRow(ctx, `SELECT same FROM same_event_verdicts WHERE article_a = $1 AND article_b = $2`, a, b).Scan(&same)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	return same, err == nil, err
}

func (r *StoryRepo) SaveVerdict(ctx context.Context, a, b string, same bool) error {
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO same_event_verdicts (article_a, article_b, same) VALUES ($1, $2, $3)
		ON CONFLICT (article_a, article_b) DO NOTHING`, a, b, same)
	return err
}

// Join puts articleID in neighbourID's Story, or creates one holding both,
// under a transaction-scoped advisory lock.
func (r *StoryRepo) Join(ctx context.Context, articleID, neighbourID string) (string, error) {
	tx, err := r.db.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, storyLockKey); err != nil {
		return "", err
	}
	var storyID string
	err = tx.QueryRow(ctx, `
		SELECT story_id FROM story_articles WHERE article_index_id IN ($1, $2)
		ORDER BY (article_index_id = $1) DESC LIMIT 1`, neighbourID, articleID).Scan(&storyID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO stories DEFAULT VALUES RETURNING id`).Scan(&storyID)
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO story_articles (story_id, article_index_id) VALUES ($1, $2), ($1, $3)
		ON CONFLICT (article_index_id) DO NOTHING`, storyID, articleID, neighbourID); err != nil {
		return "", err
	}
	return storyID, tx.Commit(ctx)
}

const memberColumns = `a.id, COALESCE(a.source_id, ''), COALESCE(st.title, ''), COALESCE(st.type, ''),
		       a.title, a.canonical_url, COALESCE(a.author, ''), COALESCE(a.summary, ''), a.tags,
		       COALESCE(a.score, 0), a.skipped, a.published_at, COALESCE(a.links_to, ''),
		       COALESCE(a.miniflux_entry_id, 0)`

func scanMember(rows pgx.Rows, m *stories.Member, extra ...any) error {
	var typ string
	var tags []byte
	dest := append([]any{&m.ArticleID, &m.SourceID, &m.SourceTitle, &typ, &m.Title, &m.CanonicalURL, &m.Author,
		&m.Summary, &tags, &m.Score, &m.Skipped, &m.PublishedAt, &m.LinksTo, &m.EntryID}, extra...)
	if err := rows.Scan(dest...); err != nil {
		return err
	}
	m.SourceType = sources.Type(typ)
	if len(tags) > 0 {
		if err := json.Unmarshal(tags, &m.Tags); err != nil {
			return fmt.Errorf("decode article index tags: %w", err)
		}
	}
	return nil
}

// members loads the member Articles of the given Stories, by Story id.
func (r *StoryRepo) members(ctx context.Context, q querier, ids []string) (map[string][]stories.Member, error) {
	out := map[string][]stories.Member{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `
		SELECT sa.story_id, `+memberColumns+`
		FROM story_articles sa
		JOIN article_index a ON a.id = sa.article_index_id
		LEFT JOIN source_types st ON st.source_id = a.source_id
		WHERE sa.story_id = ANY($1::uuid[])
		ORDER BY sa.added_at, a.id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var storyID string
		var m stories.Member
		var typ string
		var tags []byte
		if err := rows.Scan(&storyID, &m.ArticleID, &m.SourceID, &m.SourceTitle, &typ, &m.Title, &m.CanonicalURL,
			&m.Author, &m.Summary, &tags, &m.Score, &m.Skipped, &m.PublishedAt, &m.LinksTo, &m.EntryID); err != nil {
			return nil, err
		}
		m.SourceType = sources.Type(typ)
		if len(tags) > 0 {
			if err := json.Unmarshal(tags, &m.Tags); err != nil {
				return nil, fmt.Errorf("decode article index tags: %w", err)
			}
		}
		out[storyID] = append(out[storyID], m)
	}
	return out, rows.Err()
}

// querier is a pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Story is one Story for the PWA, with its current Vote.
func (r *StoryRepo) Story(ctx context.Context, id string) (pwa.Story, error) {
	story := pwa.Story{ID: id}
	err := r.db.pool.QueryRow(ctx, `
		SELECT COALESCE(f.vote, '') FROM stories s LEFT JOIN story_votes f ON f.story_id = s.id WHERE s.id = $1`, id).Scan(&story.Vote)
	if errors.Is(err, pgx.ErrNoRows) {
		return pwa.Story{}, preferenceexport.ErrNotFound
	}
	if err != nil {
		return pwa.Story{}, err
	}
	members, err := r.members(ctx, r.db.pool, []string{id})
	story.Members = members[id]
	return story, err
}

// OpenStory records the Story's first Open only.
func (r *StoryRepo) OpenStory(ctx context.Context, id string) error {
	tag, err := r.db.pool.Exec(ctx, `UPDATE stories SET opened_at = COALESCE(opened_at, NOW()) WHERE id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return preferenceexport.ErrNotFound
	}
	return err
}

// VoteStory keeps the Story's one current Vote, as ExplicitFeedbackRepo does
// an Article's.
// It returns when the Story was first voted on.
func (r *StoryRepo) VoteStory(ctx context.Context, id string, vote pwa.Vote) (time.Time, error) {
	var createdAt time.Time
	err := r.db.pool.QueryRow(ctx, `
		INSERT INTO story_votes (story_id, vote)
		SELECT $1, $2 WHERE EXISTS (SELECT 1 FROM stories WHERE id = $1)
		ON CONFLICT (story_id) DO UPDATE
		SET vote = EXCLUDED.vote,
		    updated_at = CASE WHEN story_votes.vote IS DISTINCT FROM EXCLUDED.vote THEN NOW() ELSE story_votes.updated_at END
		RETURNING created_at`, id, string(vote)).Scan(&createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, preferenceexport.ErrNotFound
	}
	return createdAt, err
}

// Signals is each opened or voted Story once: one piece of evidence with its
// headline, tag, Sources and Coverage, never one per member Article.
func (r *StoryRepo) Signals(ctx context.Context) ([]preferenceexport.Signal, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT s.id, s.opened_at, COALESCE(f.vote, ''),
		       COALESCE((SELECT e->>'Section'
		                 FROM digest_artifacts d CROSS JOIN LATERAL jsonb_array_elements(d.selection) e
		                 WHERE e->>'ID' = s.id::text
		                 ORDER BY d.digest_date DESC LIMIT 1), '')
		FROM stories s LEFT JOIN story_votes f ON f.story_id = s.id
		WHERE s.opened_at IS NOT NULL OR f.vote IS NOT NULL
		ORDER BY s.opened_at NULLS LAST, f.updated_at NULLS LAST, s.id`)
	if err != nil {
		return nil, err
	}
	var signals []preferenceexport.Signal
	var ids []string
	for rows.Next() {
		var s preferenceexport.Signal
		var section string
		if err := rows.Scan(&s.StoryID, &s.OpenedAt, &s.Vote, &section); err != nil {
			rows.Close()
			return nil, err
		}
		s.Kind, s.Section = preferenceexport.KindStory, digestartifact.SectionLabel(section)
		signals = append(signals, s)
		ids = append(ids, s.StoryID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	members, err := r.members(ctx, r.db.pool, ids)
	if err != nil {
		return nil, err
	}
	for i := range signals {
		m := members[signals[i].StoryID]
		signals[i].Title = stories.Headline(m).Title
		if tag := stories.Tag(m); tag != "" {
			signals[i].Tags = []string{tag}
		}
		signals[i].Sources = stories.SourceTitles(m)
		signals[i].Coverage = stories.Coverage(m)
	}
	return signals, nil
}

// WindowStories are the Stories with a member enriched in [since, until),
// each with all its members, for the Digest's pool. A member that was offered
// as a Discovery in an Evening Set is left out (#315), and its Source with it;
// the Story stays with the others.
func (r *StoryRepo) WindowStories(ctx context.Context, since, until time.Time) ([]digestartifact.WindowStory, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT DISTINCT sa.story_id
		FROM story_articles sa JOIN article_index a ON a.id = sa.article_index_id
		WHERE a.processing_status = 'complete' AND a.enriched_at >= $1 AND a.enriched_at < $2`, since, until)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	members, err := r.members(ctx, r.db.pool, ids)
	if err != nil {
		return nil, err
	}
	rows, err = r.db.pool.Query(ctx, `
		SELECT a.id FROM story_articles sa JOIN article_index a ON a.id = sa.article_index_id
		WHERE sa.story_id = ANY($1::uuid[]) AND `+offeredAsDiscovery(`a.id`, `COALESCE(a.links_to, a.canonical_url)`), ids)
	if err != nil {
		return nil, err
	}
	offered, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := make([]digestartifact.WindowStory, 0, len(ids))
	for _, id := range ids {
		left := slices.DeleteFunc(members[id], func(m stories.Member) bool { return slices.Contains(offered, m.ArticleID) })
		if len(left) > 0 {
			out = append(out, digestartifact.WindowStory{ID: id, Members: left})
		}
	}
	return out, nil
}
