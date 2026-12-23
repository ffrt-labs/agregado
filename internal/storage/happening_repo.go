package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/happenings"
	"github.com/felipeafreitas/agregado/internal/pwa"
)

// HappeningRepo keeps Happenings and how each issue announced them (000035).
type HappeningRepo struct{ db *DB }

func NewHappeningRepo(db *DB) *HappeningRepo { return &HappeningRepo{db: db} }

// SaveHappenings stores the Happenings a Listings issue announced and
// completes the issue in one transaction. An issue no longer being processed
// is refused, so none is ever stored twice.
func (r *HappeningRepo) SaveHappenings(ctx context.Context, issueID string, found []happenings.Happening) error {
	return pgx.BeginFunc(ctx, r.db.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE article_index
			SET processing_status = 'complete', failure_reason = NULL, enriched_at = NOW(), updated_at = NOW()
			WHERE id = $1 AND kind = 'listings_issue' AND processing_status = 'processing'`, issueID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("%s is not a Listings issue being processed", issueID)
		}
		for i, h := range found {
			var starts, ends *time.Time
			if !h.When.Unclear() {
				starts, ends = &h.When.Start, &h.When.End
			}
			var id string
			err := tx.QueryRow(ctx, `
				INSERT INTO happenings (title, description, venue, district, url, starts_on, ends_on, days, start_time)
				VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6::date, $7::date, $8::date[], NULLIF($9, '')::time)
				RETURNING id`,
				h.Title, h.Description, h.Venue, h.District, h.URL, starts, ends, h.When.Days, h.Time).Scan(&id)
			if err != nil {
				return fmt.Errorf("happening %q: %w", h.Title, err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO happening_announcements (issue_id, position, happening_id, headline, date_text, url, period_start, period_end)
				VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7::date, $8::date)`,
				issueID, i+1, id, h.Announced.Headline, h.Announced.DateText, h.URL, h.Announced.Period.Start, h.Announced.Period.End); err != nil {
				return fmt.Errorf("announce happening %q: %w", h.Title, err)
			}
		}
		return nil
	})
}

// ComingUp lists every stored Happening, over or not, by first day and time,
// those date unclear last. Each has its newest announcement and the Sources
// that announced it, the first to do so first. What is still ahead is
// happenings.ComingUp's to say.
func (r *HappeningRepo) ComingUp(ctx context.Context) ([]happenings.Listed, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT h.title, h.description, h.venue, h.district, COALESCE(h.url, ''), h.starts_on, h.ends_on, h.days,
		       COALESCE(to_char(h.start_time, 'HH24:MI'), ''), a.headline, a.date_text, a.period_start, a.period_end, s.names
		FROM happenings h
		JOIN LATERAL (
		    SELECT a.* FROM happening_announcements a WHERE a.happening_id = h.id
		    ORDER BY a.period_end DESC, a.issue_id, a.position LIMIT 1
		) a ON true
		CROSS JOIN LATERAL (
		    SELECT COALESCE(array_agg(name ORDER BY since, name), '{}') AS names
		    FROM (
		        SELECT COALESCE(NULLIF(st.title, ''), 'Source ' || issue.source_id) AS name, MIN(issue.created_at) AS since
		        FROM happening_announcements an
		        JOIN article_index issue ON issue.id = an.issue_id
		        LEFT JOIN source_types st ON st.source_id = issue.source_id
		        WHERE an.happening_id = h.id AND issue.source_id <> ''
		        GROUP BY issue.source_id, st.title
		    ) named
		) s
		ORDER BY h.starts_on NULLS LAST, h.start_time NULLS FIRST, h.ends_on, h.title, h.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []happenings.Listed
	for rows.Next() {
		var h happenings.Listed
		var starts, ends *time.Time
		if err := rows.Scan(&h.Title, &h.Description, &h.Venue, &h.District, &h.URL, &starts, &ends, &h.When.Days, &h.Time,
			&h.Announced.Headline, &h.Announced.DateText, &h.Announced.Period.Start, &h.Announced.Period.End, &h.Sources); err != nil {
			return nil, err
		}
		if starts != nil && ends != nil {
			h.When.Start, h.When.End = *starts, *ends
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

var (
	_ articleindex.HappeningStore = (*HappeningRepo)(nil)
	_ pwa.Happenings              = (*HappeningRepo)(nil)
	_ digestartifact.Happenings   = (*HappeningRepo)(nil)
)
