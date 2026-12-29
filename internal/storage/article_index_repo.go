package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/pwa"
	"github.com/jackc/pgx/v5"
)

// articleKinds are the article_index kinds that are Articles, for SQL. The
// other rows are the claims of Roundup and Listings issues, which no query
// for Articles may return.
const articleKinds = `('article', 'roundup_item')`

// ArticleIndexRepo persists only derived Article data. It deliberately has no
// content column or method that could write one.
type ArticleIndexRepo struct{ db *DB }

func NewArticleIndexRepo(db *DB) *ArticleIndexRepo { return &ArticleIndexRepo{db: db} }

func (r *ArticleIndexRepo) Create(ctx context.Context, record articleindex.Record) (articleindex.Record, bool, error) {
	if record.Kind == "" {
		record.Kind = articleindex.KindArticle
	}
	row := r.db.pool.QueryRow(ctx, `
		INSERT INTO article_index(miniflux_entry_id, source_id, canonical_url, title, author, published_at, processing_status,
		                          kind, parent_id, position, links_to)
		VALUES ($1, NULLIF($2, ''), $3, $4, NULLIF($5, ''), $6, 'processing', $7, NULLIF($8, '')::uuid, NULLIF($9, 0), NULLIF($10, ''))
		ON CONFLICT (canonical_url) DO NOTHING
		RETURNING id, processing_status`, record.MinifluxEntryID, record.SourceID, record.CanonicalURL, record.Title, record.Author, record.PublishedAt,
		string(record.Kind), record.ParentID, record.Position, record.LinksTo)
	err := row.Scan(&record.ID, &record.Status)
	if err == nil {
		return record, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return articleindex.Record{}, false, err
	}

	var tags []byte
	var kind string
	err = r.db.pool.QueryRow(ctx, `
		-- miniflux_entry_id is NULL for Articles migrated out of the old
		-- Postgres (issue #83): they never existed in Miniflux. 0 is the
		-- "no entry to decorate" sentinel the Record carries.
		SELECT id, COALESCE(miniflux_entry_id, 0), COALESCE(source_id, ''), canonical_url, title, COALESCE(author, ''), published_at,
		       COALESCE(summary, ''), tags, COALESCE(score, 0), processing_status, COALESCE(failure_reason, ''),
		       kind, COALESCE(parent_id::text, ''), COALESCE(position, 0), COALESCE(links_to, '')
		FROM article_index WHERE canonical_url = $1`, record.CanonicalURL).Scan(
		&record.ID, &record.MinifluxEntryID, &record.SourceID, &record.CanonicalURL, &record.Title, &record.Author,
		&record.PublishedAt, &record.Summary, &tags, &record.Score, &record.Status, &record.FailureReason,
		&kind, &record.ParentID, &record.Position, &record.LinksTo)
	if err != nil {
		return articleindex.Record{}, false, err
	}
	record.Kind = articleindex.Kind(kind)
	if err := json.Unmarshal(tags, &record.Tags); err != nil {
		return articleindex.Record{}, false, fmt.Errorf("decode article index tags: %w", err)
	}
	return record, false, nil
}

func (r *ArticleIndexRepo) Complete(ctx context.Context, record articleindex.Record) error {
	tags, err := json.Marshal(record.Tags)
	if err != nil {
		return err
	}
	_, err = r.db.pool.Exec(ctx, `
		UPDATE article_index
		SET summary = $2, tags = $3, score = $4, skipped = $5, processing_status = 'complete', failure_reason = NULL, enriched_at = NOW(), updated_at = NOW()
		WHERE id = $1`, record.ID, record.Summary, tags, record.Score, record.Skipped)
	return err
}

// CompleteIssue marks a Roundup issue split. It gets no Summary, tags or
// Score: it is not an Article (000030).
func (r *ArticleIndexRepo) CompleteIssue(ctx context.Context, id string) error {
	_, err := r.db.pool.Exec(ctx, `
		UPDATE article_index
		SET processing_status = 'complete', failure_reason = NULL, enriched_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND kind = 'roundup_issue'`, id)
	return err
}

func (r *ArticleIndexRepo) Fail(ctx context.Context, id, reason string) error {
	_, err := r.db.pool.Exec(ctx, `UPDATE article_index SET processing_status = 'failed', failure_reason = $2, updated_at = NOW() WHERE id = $1`, id, reason)
	return err
}

// Open records the first Open only. The unchanged timestamp makes repeated
// click-throughs indistinguishable from a single weak preference signal.
// It also returns that first Open's time, and where the Open leads: a
// Roundup item's link, else the canonical URL. A Roundup or Listings issue is
// not an Article, so it has no Open and no page.
func (r *ArticleIndexRepo) Open(ctx context.Context, id string) (string, time.Time, error) {
	var canonicalURL string
	var openedAt time.Time
	err := r.db.pool.QueryRow(ctx, `
		UPDATE article_index
		SET opened_at = COALESCE(opened_at, NOW())
		WHERE id = $1 AND kind IN `+articleKinds+`
		RETURNING COALESCE(links_to, canonical_url), opened_at`, id).Scan(&canonicalURL, &openedAt)
	if err != nil {
		return "", time.Time{}, orNotFound(err)
	}
	return canonicalURL, openedAt, nil
}

// Article is one record for the PWA's Article page, with its current Vote.
// A Roundup item's CanonicalURL is the URL it links to: the page links out
// there, not to the issue.
// Reading it records nothing; the page records the Open through Open.
func (r *ArticleIndexRepo) Article(ctx context.Context, id string) (pwa.Article, error) {
	var a pwa.Article
	var tags []byte
	err := r.db.pool.QueryRow(ctx, `
		SELECT a.id, a.title, COALESCE(a.links_to, a.canonical_url), COALESCE(a.author, ''), COALESCE(a.source_id, ''),
		       COALESCE(a.summary, ''), a.tags, COALESCE(a.score, 0), COALESCE(f.vote, '')
		FROM article_index a
		LEFT JOIN article_index_feedback f ON f.article_index_id = a.id
		WHERE a.id = $1 AND a.kind IN `+articleKinds, id).Scan(&a.ID, &a.Title, &a.CanonicalURL, &a.Author, &a.SourceID, &a.Summary, &tags, &a.Score, &a.Vote)
	if errors.Is(err, pgx.ErrNoRows) {
		return pwa.Article{}, preferenceexport.ErrNotFound
	}
	if err != nil {
		return pwa.Article{}, err
	}
	if len(tags) > 0 {
		if err := json.Unmarshal(tags, &a.Tags); err != nil {
			return pwa.Article{}, fmt.Errorf("decode article index tags: %w", err)
		}
	}
	return a, nil
}

// Signals returns each Article at most once, with its first Open and its one
// current explicit vote. The Article Index has no Bookmark or Karakeep data.
func (r *ArticleIndexRepo) Signals(ctx context.Context) ([]preferenceexport.Signal, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT a.id, a.canonical_url, a.title, COALESCE(a.author, ''), COALESCE(a.source_id, ''),
		       COALESCE(a.summary, ''), a.tags, a.opened_at, COALESCE(f.vote, '')
		FROM article_index a
		LEFT JOIN article_index_feedback f ON f.article_index_id = a.id
		WHERE (a.opened_at IS NOT NULL OR f.vote IS NOT NULL) AND a.kind IN `+articleKinds+`
		ORDER BY a.opened_at NULLS LAST, f.updated_at NULLS LAST, a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var signals []preferenceexport.Signal
	for rows.Next() {
		var signal preferenceexport.Signal
		var tags []byte
		if err := rows.Scan(&signal.ArticleID, &signal.CanonicalURL, &signal.Title, &signal.Author, &signal.SourceID,
			&signal.Summary, &tags, &signal.OpenedAt, &signal.Vote); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tags, &signal.Tags); err != nil {
			return nil, fmt.Errorf("decode preference signal tags: %w", err)
		}
		signals = append(signals, signal)
	}
	return signals, rows.Err()
}

// Backdate makes an Article look enriched earlier, and a Roundup's issue with
// all its items. Only the seed uses it (internal/seed).
func (r *ArticleIndexRepo) Backdate(ctx context.Context, id string, by time.Duration) error {
	_, err := r.db.pool.Exec(ctx, `UPDATE article_index SET enriched_at = enriched_at - make_interval(secs => $2) WHERE id = $1 OR parent_id = $1`, id, by.Seconds())
	return err
}
