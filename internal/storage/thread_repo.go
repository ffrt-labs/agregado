package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/pwa"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/threads"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// ThreadRepo keeps Threads (000033): Story embeddings, continuation
// verdicts and stories.continues_story_id, set only on the newer Story.
// An earlier Story's Write-up is always one saved with a persisted Edition,
// so a Thread links only to pages that exist.
type ThreadRepo struct{ db *DB }

func NewThreadRepo(db *DB) *ThreadRepo { return &ThreadRepo{db: db} }

// parseVector reads pgvector's text form, "[0.5,-1]".
func parseVector(s string) ([]float32, error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil, fmt.Errorf("vector %q: not in brackets", s)
	}
	body := strings.TrimSpace(s[1 : len(s)-1])
	if body == "" {
		return []float32{}, nil
	}
	parts := strings.Split(body, ",")
	out := make([]float32, len(parts))
	for i, p := range parts {
		x, err := strconv.ParseFloat(strings.TrimSpace(p), 32)
		if err != nil {
			return nil, fmt.Errorf("vector: %w", err)
		}
		out[i] = float32(x)
	}
	return out, nil
}

// published is the Write-ups of persisted Editions: a Write-up saved for a
// date whose Digest was empty was never sent.
const published = `edition_writeups w JOIN digest_artifacts d ON d.digest_date = w.digest_date`

func (r *ThreadRepo) State(ctx context.Context, storyID string, day time.Time) (threads.State, error) {
	var continues *string
	var before bool
	err := r.db.pool.QueryRow(ctx, `
		SELECT s.continues_story_id::text,
		       EXISTS (SELECT 1 FROM `+published+` WHERE w.story_id = s.id AND w.digest_date < $2)
		FROM stories s WHERE s.id = $1`, storyID, day).Scan(&continues, &before)
	if err == pgx.ErrNoRows {
		return threads.State{}, nil
	}
	if err != nil {
		return threads.State{}, err
	}
	state := threads.State{WrittenBefore: before}
	if continues != nil {
		state.Continues = *continues
	}
	return state, nil
}

func (r *ThreadRepo) Earlier(ctx context.Context, storyID string, before time.Time) (threads.Earlier, bool, error) {
	var raw []byte
	var day time.Time
	err := r.db.pool.QueryRow(ctx, `
		SELECT w.writeup, w.digest_date FROM `+published+`
		WHERE w.story_id = $1 AND w.digest_date < $2
		ORDER BY w.digest_date DESC LIMIT 1`, storyID, before).Scan(&raw, &day)
	if err == pgx.ErrNoRows {
		return threads.Earlier{}, false, nil
	}
	if err != nil {
		return threads.Earlier{}, false, err
	}
	var w writeups.WriteUp
	if err := json.Unmarshal(raw, &w); err != nil {
		return threads.Earlier{}, false, err
	}
	return threads.Earlier{StoryID: storyID, Date: day, WriteUp: w}, true, nil
}

func (r *ThreadRepo) MemberEmbeddings(ctx context.Context, storyID string) ([]stories.Vector, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT e.model, e.embedding::text
		FROM story_articles sa JOIN article_embeddings e ON e.article_index_id = sa.article_index_id
		WHERE sa.story_id = $1`, storyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stories.Vector
	for rows.Next() {
		var model, text string
		if err := rows.Scan(&model, &text); err != nil {
			return nil, err
		}
		values, err := parseVector(text)
		if err != nil {
			return nil, err
		}
		out = append(out, stories.Vector{Model: model, Values: values})
	}
	return out, rows.Err()
}

// SaveStoryEmbedding replaces the Story's embedding of v's model. It is
// called only before the Story is first published, while it may still gain
// members.
func (r *ThreadRepo) SaveStoryEmbedding(ctx context.Context, storyID string, v stories.Vector) error {
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO story_embeddings (story_id, model, embedding) VALUES ($1, $2, $3::vector)
		ON CONFLICT (story_id, model) DO UPDATE SET embedding = EXCLUDED.embedding, created_at = NOW()`,
		storyID, v.Model, vectorLiteral(v.Values))
	return err
}

// Nearest compares only embeddings of v's model (the CTE is materialized so
// no other dimension meets the distance operator). A candidate is a Story
// created before storyID with a Write-up in a persisted Edition in
// [Since, Before), taken at its newest such Edition. A Story already
// continued by another Story of those Editions is left out: a Thread is
// continued from its newest Story, so it stays a chain.
func (r *ThreadRepo) Nearest(ctx context.Context, storyID string, v stories.Vector, q threads.Query) ([]threads.Earlier, error) {
	rows, err := r.db.pool.Query(ctx, `
		WITH same_model AS MATERIALIZED (
		    SELECT se.story_id, se.embedding
		    FROM story_embeddings se JOIN stories s ON s.id = se.story_id
		    WHERE se.model = $2 AND se.story_id <> $1
		      AND s.created_at < (SELECT created_at FROM stories WHERE id = $1)
		), latest AS (
		    SELECT DISTINCT ON (w.story_id) w.story_id, w.digest_date, w.writeup
		    FROM `+published+`
		    WHERE w.digest_date >= $4 AND w.digest_date < $5
		      AND w.story_id IN (SELECT story_id FROM same_model)
		    ORDER BY w.story_id, w.digest_date DESC
		), near AS (
		    SELECT l.story_id, l.digest_date, l.writeup, m.embedding <=> $3::vector AS distance
		    FROM latest l JOIN same_model m ON m.story_id = l.story_id
		)
		SELECT near.story_id::text, near.digest_date, near.writeup
		FROM near
		WHERE near.distance <= $6
		  AND NOT EXISTS (
		      SELECT 1 FROM stories c JOIN `+published+` ON w.story_id = c.id
		      WHERE c.continues_story_id = near.story_id AND c.id <> $1 AND w.digest_date < $5)
		ORDER BY near.distance
		LIMIT $7`,
		storyID, v.Model, vectorLiteral(v.Values), q.Since, q.Before, q.MaxDistance, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []threads.Earlier
	for rows.Next() {
		var e threads.Earlier
		var raw []byte
		if err := rows.Scan(&e.StoryID, &e.Date, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &e.WriteUp); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *ThreadRepo) Verdict(ctx context.Context, newer, earlier string) (bool, bool, error) {
	var continues bool
	err := r.db.pool.QueryRow(ctx, `
		SELECT continues FROM continuation_verdicts WHERE story_id = $1 AND earlier_story_id = $2`, newer, earlier).Scan(&continues)
	if err == pgx.ErrNoRows {
		return false, false, nil
	}
	return continues, err == nil, err
}

func (r *ThreadRepo) SaveVerdict(ctx context.Context, newer, earlier string, continues bool) error {
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO continuation_verdicts (story_id, earlier_story_id, continues) VALUES ($1, $2, $3)
		ON CONFLICT (story_id, earlier_story_id) DO NOTHING`, newer, earlier, continues)
	return err
}

// Continue sets newer's one link, unless set already, and returns it: only
// the newer Story's row is written.
func (r *ThreadRepo) Continue(ctx context.Context, newer, earlier string) (string, error) {
	var linked string
	err := r.db.pool.QueryRow(ctx, `
		WITH linked AS (
		    UPDATE stories SET continues_story_id = $2 WHERE id = $1 AND continues_story_id IS NULL
		    RETURNING continues_story_id
		)
		SELECT continues_story_id::text FROM linked
		UNION ALL
		SELECT continues_story_id::text FROM stories WHERE id = $1 AND continues_story_id IS NOT NULL
		LIMIT 1`, newer, earlier).Scan(&linked)
	return linked, err
}

// Thread walks continues_story_id from storyID back to the Thread's first
// Story, newest first, each with its Write-up in its newest persisted
// Edition before before (any when zero). An earlier Story with no such
// Write-up is left out: its link would not resolve.
func (r *ThreadRepo) Thread(ctx context.Context, storyID string, before time.Time) ([]writeups.Previous, error) {
	var bound *time.Time
	if !before.IsZero() {
		bound = &before
	}
	rows, err := r.db.pool.Query(ctx, `
		WITH RECURSIVE chain (id, depth) AS (
		    SELECT continues_story_id, 1 FROM stories WHERE id = $1 AND continues_story_id IS NOT NULL
		    UNION ALL
		    SELECT s.continues_story_id, c.depth + 1
		    FROM chain c JOIN stories s ON s.id = c.id
		    WHERE s.continues_story_id IS NOT NULL AND c.depth < 100
		)
		SELECT c.id::text, latest.digest_date, latest.writeup
		FROM chain c
		JOIN LATERAL (
		    SELECT w.digest_date, w.writeup FROM `+published+`
		    WHERE w.story_id = c.id AND ($2::date IS NULL OR w.digest_date < $2::date)
		    ORDER BY w.digest_date DESC LIMIT 1
		) latest ON true
		ORDER BY c.depth`, storyID, bound)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []writeups.Previous
	for rows.Next() {
		var p writeups.Previous
		var raw []byte
		if err := rows.Scan(&p.StoryID, &p.Date, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &p.WriteUp); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

var (
	_ threads.Store = (*ThreadRepo)(nil)
	_ pwa.Threads   = (*ThreadRepo)(nil)
)
