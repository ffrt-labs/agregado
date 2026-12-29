package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

// EveningSetRepo keeps the Evening Sets, what was done with them, and which
// Goal each Bookmark matches (000037).
type EveningSetRepo struct{ db *DB }

func NewEveningSetRepo(db *DB) *EveningSetRepo { return &EveningSetRepo{db: db} }

var _ eveningset.Store = (*EveningSetRepo)(nil)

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
		SELECT position, kind, ref, title, url, why, goal_id, goal, minutes, skipped_at, done_at, original_opened_at
		FROM evening_set_items WHERE evening = $1 ORDER BY position`, evening)
	if err != nil {
		return eveningset.Set{}, false, err
	}
	set.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (eveningset.Item, error) {
		var i eveningset.Item
		err := row.Scan(&i.Position, &i.Kind, &i.Ref, &i.Title, &i.URL, &i.Why, &i.GoalID, &i.Goal, &i.Minutes, &i.SkippedAt, &i.DoneAt, &i.OriginalOpenedAt)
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
				INSERT INTO evening_set_items (evening, position, kind, ref, title, url, why, goal_id, goal, minutes)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
				set.Evening, i.Position, i.Kind, i.Ref, i.Title, i.URL, i.Why, i.GoalID, i.Goal, i.Minutes); err != nil {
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

func (r *EveningSetRepo) Skips(ctx context.Context) (map[string]int, error) {
	return collectMap[int](ctx, r.db, `
		SELECT ref, COUNT(*) FROM evening_set_items WHERE kind = 'bookmark' AND skipped_at IS NOT NULL GROUP BY ref`)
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
