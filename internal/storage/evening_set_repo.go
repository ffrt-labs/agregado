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
// (000038), and its messages (000039, 000041).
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

func (r *EveningSetRepo) Act(ctx context.Context, id eveningset.ItemID, action eveningset.Action, at time.Time) error {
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
			FROM evening_set_items this JOIN evening_sets own USING (evening), evening_sets later
			WHERE this.evening = $1 AND this.position = $2 AND i.kind = this.kind AND i.ref = this.ref AND later.evening = i.evening
			  AND (i.evening = this.evening OR i.evening > this.evening AND this.done_at IS NULL AND NOT EXISTS (
			      SELECT 1 FROM bookmark_sightings b WHERE b.bookmark_id = i.ref AND b.marker <> ''
			      AND b.seen_at > own.built_at AND b.seen_at <= later.built_at))`
	default:
		return fmt.Errorf("no such action: %q", action)
	}
	tag, err := r.db.pool.Exec(ctx, sql, id.Evening, id.Position, at)
	if err == nil && tag.RowsAffected() == 0 {
		return eveningset.ErrNoItem
	}
	return err
}

func (r *EveningSetRepo) ToArchive(ctx context.Context) (map[string]time.Time, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT i.ref, MAX(s.built_at) FROM evening_set_items i JOIN evening_sets s USING (evening)
		WHERE i.kind = 'bookmark' AND i.done_at IS NOT NULL AND i.archived_at IS NULL GROUP BY i.ref`)
	if err != nil {
		return nil, err
	}
	done := map[string]time.Time{}
	var ref string
	var built time.Time
	_, err = pgx.ForEachRow(rows, []any{&ref, &built}, func() error { done[ref] = built; return nil })
	return done, err
}

func (r *EveningSetRepo) Archived(ctx context.Context, bookmarkID string, at time.Time) error {
	_, err := r.db.pool.Exec(ctx, `
		UPDATE evening_set_items SET archived_at = $2
		WHERE kind = 'bookmark' AND ref = $1 AND done_at IS NOT NULL AND archived_at IS NULL`, bookmarkID, at)
	return err
}

func (r *EveningSetRepo) Takeaway(ctx context.Context, id eveningset.ItemID, text string, at time.Time) error {
	tag, err := r.db.pool.Exec(ctx, `
		UPDATE evening_set_items SET takeaway = $3, takeaway_at = COALESCE(takeaway_at, $4)
		WHERE evening = $1 AND position = $2 AND kind = 'bookmark' AND goal_id <> 0`, id.Evening, id.Position, text, at)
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
	var start *time.Time
	if err := r.db.pool.QueryRow(ctx, `SELECT MIN(evening) FROM evening_sets WHERE notified_at IS NOT NULL`).Scan(&start); err != nil {
		return record, err
	}
	if start != nil {
		record.Start = *start
	}
	rows, err := r.db.pool.Query(ctx, `SELECT evening FROM evening_sets WHERE opened_at IS NOT NULL ORDER BY evening`)
	if err != nil {
		return record, err
	}
	if record.Opened, err = pgx.CollectRows(rows, pgx.RowTo[time.Time]); err != nil {
		return record, err
	}
	rows, err = r.db.pool.Query(ctx, `
		SELECT evening, goal, title, url, takeaway FROM evening_set_items
		WHERE takeaway IS NOT NULL ORDER BY evening DESC, position DESC`)
	if err != nil {
		return record, err
	}
	if record.Takeaways, err = pgx.CollectRows(rows, pgx.RowToStructByPos[eveningset.Written]); err != nil {
		return record, err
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

func (r *EveningSetRepo) Matches(ctx context.Context, goalsVersion string) (map[string]eveningset.Match, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT bookmark_id, COALESCE(goal_id, 0), asked_at, retry_at, failures
		FROM bookmark_goal_matches WHERE goals_version = $1`, goalsVersion)
	if err != nil {
		return nil, err
	}
	matches := map[string]eveningset.Match{}
	var (
		id      string
		m       eveningset.Match
		retryAt *time.Time
	)
	_, err = pgx.ForEachRow(rows, []any{&id, &m.GoalID, &m.At, &retryAt, &m.Failures}, func() error {
		m.RetryAt = time.Time{}
		if retryAt != nil {
			m.RetryAt = *retryAt
		}
		matches[id] = m
		return nil
	})
	return matches, err
}

func (r *EveningSetRepo) MatchCalls(ctx context.Context, at time.Time) (int, error) {
	var calls int
	err := r.db.pool.QueryRow(ctx, `SELECT COALESCE(MAX(calls), 0) FROM goal_match_calls WHERE day = $1`, eveningset.MatchDay(at)).Scan(&calls)
	return calls, err
}

func (r *EveningSetRepo) ClaimMatch(ctx context.Context, goalsVersion, bookmarkID string, at, until time.Time, limit int) (eveningset.Claim, error) {
	claim := eveningset.Taken
	noneLeft := errors.New("none left") // undoes the claim on the Bookmark
	err := pgx.BeginFunc(ctx, r.db.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO bookmark_goal_matches AS m (goals_version, bookmark_id, asked_at, retry_at) VALUES ($1, $2, $3, $4)
			ON CONFLICT (goals_version, bookmark_id) DO UPDATE SET asked_at = EXCLUDED.asked_at, retry_at = EXCLUDED.retry_at
			WHERE m.goal_id IS NULL AND m.retry_at <= $3`, goalsVersion, bookmarkID, at, until)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		tag, err = tx.Exec(ctx, `
			INSERT INTO goal_match_calls AS c (day, calls) SELECT $1::date, 1 WHERE $2::int > 0
			ON CONFLICT (day) DO UPDATE SET calls = c.calls + 1 WHERE c.calls < $2::int`, eveningset.MatchDay(at), limit)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return noneLeft
		}
		claim = eveningset.Claimed
		return nil
	})
	if errors.Is(err, noneLeft) {
		return eveningset.NoneLeft, nil
	}
	return claim, err
}

func (r *EveningSetRepo) SaveMatch(ctx context.Context, goalsVersion, bookmarkID string, goalID int64, at time.Time) error {
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO bookmark_goal_matches (goals_version, bookmark_id, goal_id, asked_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (goals_version, bookmark_id) DO UPDATE SET goal_id = EXCLUDED.goal_id, asked_at = EXCLUDED.asked_at, retry_at = NULL`,
		goalsVersion, bookmarkID, goalID, at)
	return err
}

func (r *EveningSetRepo) RetryMatch(ctx context.Context, goalsVersion, bookmarkID string, failures int, at, retryAt time.Time) error {
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO bookmark_goal_matches AS m (goals_version, bookmark_id, asked_at, retry_at, failures) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (goals_version, bookmark_id) DO UPDATE SET asked_at = EXCLUDED.asked_at, retry_at = EXCLUDED.retry_at, failures = EXCLUDED.failures
		WHERE m.goal_id IS NULL`, goalsVersion, bookmarkID, at, retryAt, failures)
	return err
}

func (r *EveningSetRepo) ClaimNotification(ctx context.Context, evening, at time.Time) (bool, error) {
	tag, err := r.db.pool.Exec(ctx, `
		UPDATE evening_sets SET notification_claimed_at = $2 WHERE evening = $1 AND notification_claimed_at IS NULL`, evening, at)
	return err == nil && tag.RowsAffected() == 1, err
}

func (r *EveningSetRepo) ClaimReminder(ctx context.Context, evening, at time.Time) (bool, error) {
	tag, err := r.db.pool.Exec(ctx, `
		UPDATE evening_sets SET reminder_claimed_at = $2, notification_claimed_at = COALESCE(notification_claimed_at, $2)
		WHERE evening = $1 AND reminder_claimed_at IS NULL`, evening, at)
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
