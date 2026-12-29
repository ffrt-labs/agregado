package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/pwa"
	"github.com/jackc/pgx/v5"
)

// DigestArtifactRepo is the durable idempotency boundary for one calendar day.
type DigestArtifactRepo struct{ db *DB }

func NewDigestArtifactRepo(db *DB) *DigestArtifactRepo { return &DigestArtifactRepo{db: db} }

// Candidates returns the Articles whose Enrichment completed since the
// previous persisted Digest ended, bounded by lookback. Both bounds are
// computed by Postgres on the same clock that stamps enriched_at, so no Go
// time ever has to agree with a TIMESTAMP column's time zone. What was offered
// as a Discovery in an Evening Set is no candidate alone (#315); a Story keeps
// all its Articles (WindowStories).
func (r *DigestArtifactRepo) Candidates(ctx context.Context, day time.Time, lookback time.Duration) (digestartifact.Pool, error) {
	var pool digestartifact.Pool
	err := r.db.pool.QueryRow(ctx, `
		SELECT GREATEST(
		         (SELECT MAX(COALESCE(window_end, created_at)) FROM digest_artifacts WHERE digest_date < $1),
		         LOCALTIMESTAMP - make_interval(secs => $2)),
		       LOCALTIMESTAMP`, day, lookback.Seconds()).Scan(&pool.Since, &pool.Until)
	if err != nil {
		return pool, err
	}
	rows, err := r.db.pool.Query(ctx, `SELECT id, COALESCE(links_to, canonical_url), title, COALESCE(summary, ''), COALESCE(source_id, ''), COALESCE(author, ''), score, tags FROM article_index WHERE processing_status = 'complete' AND kind IN `+articleKinds+` AND enriched_at >= $1 AND enriched_at < $2 AND NOT `+offeredAsDiscovery(`article_index.id`, `COALESCE(links_to, canonical_url)`)+` ORDER BY score DESC, enriched_at DESC`, pool.Since, pool.Until)
	if err != nil {
		return pool, err
	}
	defer rows.Close()
	for rows.Next() {
		var a digestartifact.Article
		var tags []byte
		if err := rows.Scan(&a.ID, &a.CanonicalURL, &a.Title, &a.Summary, &a.Source, &a.Author, &a.Score, &tags); err != nil {
			return pool, err
		}
		if err := json.Unmarshal(tags, &a.Topics); err != nil {
			return pool, err
		}
		pool.Articles = append(pool.Articles, a)
	}
	if err := rows.Err(); err != nil {
		return pool, err
	}
	rows.Close()
	// Stories with a member enriched in the window replace their members in
	// For you (#253), when they reach the minimum Coverage.
	if pool.Stories, err = NewStoryRepo(r.db).WindowStories(ctx, pool.Since, pool.Until); err != nil {
		return pool, err
	}
	if err := r.markSeen(ctx, day, pool.Stories); err != nil {
		return pool, err
	}
	settings := NewSettingsRepo(r.db)
	if pool.MinCoverage, err = settings.MinCoverage(ctx); err != nil {
		return pool, err
	}
	pool.Headlines, err = settings.HeadlineRules(ctx)
	return pool, err
}

// markSeen dates each Story by the latest Digest before day that showed it as
// an item.
func (r *DigestArtifactRepo) markSeen(ctx context.Context, day time.Time, window []digestartifact.WindowStory) error {
	ids := make([]string, len(window))
	for i, s := range window {
		ids[i] = s.ID
	}
	// The CASE keeps a selection saved as JSON null from failing the Digest.
	rows, err := r.db.pool.Query(ctx, `
		SELECT item->>'ID', MAX(d.digest_date)
		FROM digest_artifacts d
		CROSS JOIN LATERAL jsonb_array_elements(
		    CASE WHEN jsonb_typeof(d.selection) = 'array' THEN d.selection ELSE '[]'::jsonb END) item
		WHERE d.digest_date < $1 AND item->>'ID' = ANY($2::text[])
		GROUP BY 1`, day, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := map[string]time.Time{}
	for rows.Next() {
		var id string
		var on time.Time
		if err := rows.Scan(&id, &on); err != nil {
			return err
		}
		seen[id] = on
	}
	for i := range window {
		window[i].SeenOn = seen[window[i].ID]
	}
	return rows.Err()
}

func (r *DigestArtifactRepo) Find(ctx context.Context, day time.Time) (digestartifact.Artifact, bool, error) {
	return r.find(ctx, `WHERE digest_date = $1`, day)
}

// Latest is the newest persisted Digest: the PWA's current Edition. Before
// n8n builds today's, that is yesterday's.
func (r *DigestArtifactRepo) Latest(ctx context.Context) (digestartifact.Artifact, bool, error) {
	return r.find(ctx, `ORDER BY digest_date DESC LIMIT 1`)
}

// List is every persisted Edition, newest first (#258). It reads no HTML.
func (r *DigestArtifactRepo) List(ctx context.Context) ([]pwa.EditionEntry, error) {
	rows, err := r.db.pool.Query(ctx, `SELECT digest_date, subject, selected_count FROM digest_artifacts ORDER BY digest_date DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pwa.EditionEntry
	for rows.Next() {
		var e pwa.EditionEntry
		if err := rows.Scan(&e.Date, &e.Subject, &e.SelectedCount); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

var _ pwa.Editions = (*DigestArtifactRepo)(nil)

func (r *DigestArtifactRepo) find(ctx context.Context, clause string, args ...any) (digestartifact.Artifact, bool, error) {
	var a digestartifact.Artifact
	var selection []byte
	var windowStart, windowEnd *time.Time
	err := r.db.pool.QueryRow(ctx, `SELECT id, digest_date, subject, html, plain_text, selection, candidate_count, floor_pass_count, selected_count, window_start, window_end FROM digest_artifacts `+clause, args...).Scan(&a.ID, &a.Date, &a.Subject, &a.HTML, &a.Text, &selection, &a.CandidateCount, &a.FloorPassCount, &a.SelectedCount, &windowStart, &windowEnd)
	if err == pgx.ErrNoRows {
		return digestartifact.Artifact{}, false, nil
	}
	if err != nil {
		return digestartifact.Artifact{}, false, err
	}
	if windowStart != nil && windowEnd != nil {
		a.WindowStart, a.WindowEnd = *windowStart, *windowEnd
	}
	if err := json.Unmarshal(selection, &a.Items); err != nil {
		return digestartifact.Artifact{}, false, err
	}
	return a, true, nil
}
func (r *DigestArtifactRepo) Save(ctx context.Context, a digestartifact.Artifact) (digestartifact.Artifact, bool, error) {
	selection, err := json.Marshal(a.Items)
	if err != nil {
		return digestartifact.Artifact{}, false, err
	}
	err = r.db.pool.QueryRow(ctx, `INSERT INTO digest_artifacts(digest_date, subject, html, plain_text, selection, candidate_count, floor_pass_count, selected_count, window_start, window_end) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT(digest_date) DO NOTHING RETURNING id`, a.Date, a.Subject, a.HTML, a.Text, selection, a.CandidateCount, a.FloorPassCount, a.SelectedCount, a.WindowStart, a.WindowEnd).Scan(&a.ID)
	if err == nil {
		return a, true, nil
	}
	if err != pgx.ErrNoRows {
		return digestartifact.Artifact{}, false, err
	}
	// Another build saved this day first: return its Edition, not created.
	existing, found, err := r.Find(ctx, a.Date)
	if err == nil && !found {
		err = fmt.Errorf("digest artifact for %s conflicted but is not stored", a.Date.Format("2006-01-02"))
	}
	return existing, false, err
}
