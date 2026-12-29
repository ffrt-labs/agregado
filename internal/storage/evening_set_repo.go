package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

// EveningSetRepo keeps the Evening Sets, what was done with them, which
// Goal each Bookmark matches (000037), what decides which can be offered
// (000038), and the notification (000039).
type EveningSetRepo struct{ db *DB }

func NewEveningSetRepo(db *DB) *EveningSetRepo { return &EveningSetRepo{db: db} }

var (
	_ eveningset.Store             = (*EveningSetRepo)(nil)
	_ eveningset.NotificationStore = (*EveningSetRepo)(nil)
)

func (r *EveningSetRepo) Launch(ctx context.Context, at time.Time) (time.Time, error) {
	var launched time.Time
	// The update changes nothing: it makes RETURNING answer for a stored row.
	err := r.db.pool.QueryRow(ctx, `
		INSERT INTO evening_set_launch (launched_at) VALUES ($1)
		ON CONFLICT (only_row) DO UPDATE SET launched_at = evening_set_launch.launched_at
		RETURNING launched_at`, at).Scan(&launched)
	return launched, err
}

func (r *EveningSetRepo) Set(ctx context.Context, evening time.Time) (eveningset.Set, bool, error) {
	var set eveningset.Set
	err := r.db.pool.QueryRow(ctx, `SELECT evening, built_at, opened_at FROM evening_sets WHERE evening = $1`, evening).
		Scan(&set.Evening, &set.BuiltAt, &set.OpenedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return eveningset.Set{}, false, nil
	}
	if err != nil {
		return eveningset.Set{}, false, err
	}
	rows, err := r.db.pool.Query(ctx, `
		SELECT position, kind, ref, title, url, why, goal_id, goal, minutes, source, brought_back, skipped_at, done_at, original_opened_at, COALESCE(takeaway, '')
		FROM evening_set_items WHERE evening = $1 ORDER BY position`, evening)
	if err != nil {
		return eveningset.Set{}, false, err
	}
	set.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (eveningset.Item, error) {
		var i eveningset.Item
		err := row.Scan(&i.Position, &i.Kind, &i.Ref, &i.Title, &i.URL, &i.Why, &i.GoalID, &i.Goal, &i.Minutes, &i.Source, &i.BroughtBack, &i.SkippedAt, &i.DoneAt, &i.OriginalOpenedAt, &i.Takeaway)
		return i, err
	})
	return set, err == nil, err
}

func (r *EveningSetRepo) Save(ctx context.Context, set eveningset.Set) error {
	return pgx.BeginFunc(ctx, r.db.pool, func(tx pgx.Tx) error {
		// A second build waits here for the first to commit, then stops.
		tag, err := tx.Exec(ctx, `INSERT INTO evening_sets (evening, built_at) VALUES ($1, $2) ON CONFLICT (evening) DO NOTHING`, set.Evening, set.BuiltAt)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		for _, i := range set.Items {
			if _, err := tx.Exec(ctx, `
				INSERT INTO evening_set_items (evening, position, kind, ref, title, url, why, goal_id, goal, minutes, source, brought_back)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
				set.Evening, i.Position, i.Kind, i.Ref, i.Title, i.URL, i.Why, i.GoalID, i.Goal, i.Minutes, i.Source, i.BroughtBack); err != nil {
				return fmt.Errorf("item %d: %w", i.Position, err)
			}
		}
		return nil
	})
}

func (r *EveningSetRepo) Opened(ctx context.Context, evening, at time.Time) error {
	_, err := r.db.pool.Exec(ctx, `UPDATE evening_sets SET opened_at = $2 WHERE evening = $1 AND opened_at IS NULL`, evening, at)
	return err
}

func (r *EveningSetRepo) Act(ctx context.Context, evening time.Time, position int, action eveningset.Action, at time.Time) error {
	// Each keeps the first time, so a repeat changes nothing but still finds
	// the item.
	var sql string
	switch action {
	case eveningset.OpenOriginal:
		sql = `UPDATE evening_set_items SET original_opened_at = COALESCE(original_opened_at, $3) WHERE evening = $1 AND position = $2`
	case eveningset.Skip:
		sql = `UPDATE evening_set_items SET skipped_at = CASE WHEN done_at IS NULL THEN COALESCE(skipped_at, $3) END WHERE evening = $1 AND position = $2`
	case eveningset.Done:
		sql = `
			UPDATE evening_set_items i SET done_at = COALESCE(i.done_at, $3), skipped_at = NULL
			FROM evening_set_items this
			WHERE this.evening = $1 AND this.position = $2 AND i.kind = this.kind AND i.ref = this.ref
			  AND (i.evening = this.evening OR i.evening > this.evening AND this.done_at IS NULL)`
	default:
		return fmt.Errorf("no such action: %q", action)
	}
	tag, err := r.db.pool.Exec(ctx, sql, evening, position, at)
	if err == nil && tag.RowsAffected() == 0 {
		return eveningset.ErrNoItem
	}
	return err
}

func (r *EveningSetRepo) ToArchive(ctx context.Context) ([]string, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT DISTINCT ref FROM evening_set_items
		WHERE kind = 'bookmark' AND done_at IS NOT NULL AND archived_at IS NULL ORDER BY ref`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *EveningSetRepo) Archived(ctx context.Context, bookmarkID string, at time.Time) error {
	_, err := r.db.pool.Exec(ctx, `
		UPDATE evening_set_items SET archived_at = $2
		WHERE kind = 'bookmark' AND ref = $1 AND done_at IS NOT NULL AND archived_at IS NULL`, bookmarkID, at)
	return err
}

func (r *EveningSetRepo) Takeaway(ctx context.Context, evening time.Time, position int, text string, at time.Time) error {
	tag, err := r.db.pool.Exec(ctx, `
		UPDATE evening_set_items SET takeaway = $3, takeaway_at = COALESCE(takeaway_at, $4)
		WHERE evening = $1 AND position = $2 AND kind = 'bookmark' AND goal_id <> 0`, evening, position, text, at)
	if err == nil && tag.RowsAffected() == 0 {
		return eveningset.ErrNoItem
	}
	return err
}

func (r *EveningSetRepo) Record(ctx context.Context) (eveningset.Record, error) {
	var record eveningset.Record
	err := r.db.pool.QueryRow(ctx, `SELECT launched_at FROM evening_set_launch`).Scan(&record.Launch)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return record, err
	}
	for sql, evenings := range map[string]*[]time.Time{
		`SELECT evening FROM evening_sets WHERE opened_at IS NOT NULL ORDER BY evening`:     &record.Opened,
		`SELECT evening FROM evening_set_items WHERE takeaway IS NOT NULL ORDER BY evening`: &record.Takeaways,
	} {
		rows, err := r.db.pool.Query(ctx, sql)
		if err != nil {
			return record, err
		}
		if *evenings, err = pgx.CollectRows(rows, pgx.RowTo[time.Time]); err != nil {
			return record, err
		}
	}
	return record, nil
}

func (r *EveningSetRepo) Saw(ctx context.Context, markers map[string][]string, at time.Time) error {
	var ids, all []string
	for id, seen := range markers {
		for _, marker := range append([]string{""}, seen...) {
			ids, all = append(ids, id), append(all, marker)
		}
	}
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO bookmark_sightings (bookmark_id, marker, seen_at)
		SELECT DISTINCT id, marker, $3::timestamptz FROM unnest($1::text[], $2::text[]) AS seen (id, marker)
		ON CONFLICT DO NOTHING`, ids, all, at)
	return err
}

func (r *EveningSetRepo) Expire(ctx context.Context, bookmarkIDs []string, at time.Time) error {
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO bookmark_expiries (bookmark_id, expired_at) SELECT id, $2 FROM unnest($1::text[]) id
		ON CONFLICT (bookmark_id) DO UPDATE SET expired_at = EXCLUDED.expired_at`, bookmarkIDs, at)
	return err
}

func (r *EveningSetRepo) Pasts(ctx context.Context) (map[string]eveningset.Past, error) {
	pasts := map[string]eveningset.Past{}
	// read calls add with the Past each row is about.
	read := func(sql string, scans []any, add func(*eveningset.Past)) error {
		rows, err := r.db.pool.Query(ctx, sql)
		if err != nil {
			return err
		}
		var id string
		_, err = pgx.ForEachRow(rows, append([]any{&id}, scans...), func() error {
			past := pasts[id]
			add(&past)
			pasts[id] = past
			return nil
		})
		return err
	}
	var (
		marker string
		at     time.Time
		goal   int64
	)
	return pasts, errors.Join(
		read(`SELECT bookmark_id, marker, seen_at FROM bookmark_sightings`, []any{&marker, &at}, func(p *eveningset.Past) {
			if p.Seen == nil {
				p.Seen = map[string]time.Time{}
			}
			p.Seen[marker] = at
		}),
		read(`SELECT bookmark_id, expired_at FROM bookmark_expiries`, []any{&at}, func(p *eveningset.Past) {
			expired := at
			p.ExpiredAt = &expired
		}),
		read(`SELECT ref, evening FROM evening_set_items WHERE kind = 'bookmark' AND skipped_at IS NOT NULL ORDER BY evening`, []any{&at}, func(p *eveningset.Past) {
			p.Skipped = append(p.Skipped, at)
		}),
		read(`SELECT ref, goal_id FROM evening_set_items JOIN evening_sets USING (evening) WHERE brought_back AND opened_at IS NOT NULL ORDER BY evening`, []any{&goal}, func(p *eveningset.Past) {
			p.BroughtBackBy = append(p.BroughtBackBy, goal)
		}),
	)
}

func (r *EveningSetRepo) DiscoveryTrial(ctx context.Context) (eveningset.DiscoveryTrial, error) {
	var t eveningset.DiscoveryTrial
	err := r.db.pool.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE i.goal_id <> 0), COUNT(i.original_opened_at) FILTER (WHERE i.goal_id <> 0),
		       COUNT(*) FILTER (WHERE i.goal_id = 0), COUNT(i.original_opened_at) FILTER (WHERE i.goal_id = 0)
		FROM evening_set_items i JOIN evening_sets s ON s.evening = i.evening
		WHERE i.kind = 'discovery' AND s.opened_at IS NOT NULL`).
		Scan(&t.Fitting.Shown, &t.Fitting.Opened, &t.Surprise.Shown, &t.Surprise.Opened)
	return t, err
}

func (r *EveningSetRepo) Matches(ctx context.Context, goalsVersion string) (map[string]int64, error) {
	return collectMap[int64](ctx, r.db, `SELECT bookmark_id, goal_id FROM bookmark_goal_matches WHERE goals_version = $1`, goalsVersion)
}

func (r *EveningSetRepo) SaveMatch(ctx context.Context, goalsVersion, bookmarkID string, goalID int64) error {
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO bookmark_goal_matches (goals_version, bookmark_id, goal_id) VALUES ($1, $2, $3)
		ON CONFLICT (goals_version, bookmark_id) DO NOTHING`, goalsVersion, bookmarkID, goalID)
	return err
}

func (r *EveningSetRepo) TakeMatchCall(ctx context.Context, day time.Time, limit int) (bool, error) {
	tag, err := r.db.pool.Exec(ctx, `
		INSERT INTO goal_match_calls AS c (day, calls) SELECT $1::date, 1 WHERE $2::int > 0
		ON CONFLICT (day) DO UPDATE SET calls = c.calls + 1 WHERE c.calls < $2::int`, day, limit)
	return err == nil && tag.RowsAffected() == 1, err
}

func (r *EveningSetRepo) ClaimNotification(ctx context.Context, evening, at time.Time) (bool, error) {
	tag, err := r.db.pool.Exec(ctx, `
		UPDATE evening_sets SET notification_claimed_at = $2 WHERE evening = $1 AND notification_claimed_at IS NULL`, evening, at)
	return err == nil && tag.RowsAffected() == 1, err
}

func (r *EveningSetRepo) NotificationSent(ctx context.Context, evening, at time.Time) error {
	tag, err := r.db.pool.Exec(ctx, `
		UPDATE evening_sets SET notified_at = COALESCE(notified_at, $2)
		WHERE evening = $1 AND notification_claimed_at IS NOT NULL`, evening, at)
	if err == nil && tag.RowsAffected() == 0 {
		return eveningset.ErrNotClaimed
	}
	return err
}

func (r *EveningSetRepo) IgnoredInARow(ctx context.Context, since, before time.Time) (int, error) {
	var n int
	err := r.db.pool.QueryRow(ctx, `
		WITH notified AS (
			SELECT s.evening, s.opened_at IS NOT NULL OR EXISTS (
				SELECT 1 FROM evening_set_items i WHERE i.evening = s.evening
				AND COALESCE(i.done_at, i.skipped_at, i.original_opened_at) IS NOT NULL) AS used
			FROM evening_sets s WHERE s.notified_at >= $1 AND s.evening < $2
		)
		SELECT COUNT(*) FROM notified
		WHERE evening > COALESCE((SELECT MAX(evening) FROM notified WHERE used), '-infinity')`, since, before).Scan(&n)
	return n, err
}

// collectMap reads rows of a text key and a value.
func collectMap[V any](ctx context.Context, db *DB, sql string, args ...any) (map[string]V, error) {
	rows, err := db.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]V{}
	var key string
	var value V
	_, err = pgx.ForEachRow(rows, []any{&key, &value}, func() error { out[key] = value; return nil })
	return out, err
}
