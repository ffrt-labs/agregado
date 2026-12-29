package storage

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/goals"
)

// GoalRepo keeps the reader's Goals (000036).
type GoalRepo struct{ db *DB }

func NewGoalRepo(db *DB) *GoalRepo { return &GoalRepo{db: db} }

const goalColumns = `id, title, why, active_slot IS NOT NULL, activated_at`

func scanGoal(row pgx.CollectableRow) (goals.Goal, error) {
	var g goals.Goal
	err := row.Scan(&g.ID, &g.Title, &g.Why, &g.Active, &g.ActivatedAt)
	return g, err
}

// Goals are all of them, active and Parked, the oldest first.
func (r *GoalRepo) Goals(ctx context.Context) (goals.List, error) {
	rows, err := r.db.pool.Query(ctx, `SELECT `+goalColumns+` FROM goals ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanGoal)
}

// Add stores a new Goal, active when asked and a place is free. With three
// active already it is stored Parked, and the Goal returned says so.
func (r *GoalRepo) Add(ctx context.Context, text goals.Text, active bool) (goals.Goal, error) {
	var g goals.Goal
	err := r.change(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `INSERT INTO goals (title, why) VALUES ($1, $2) RETURNING `+goalColumns, text.Title, text.Why)
		if err != nil {
			return err
		}
		if g, err = pgx.CollectExactlyOneRow(rows, scanGoal); err != nil || !active {
			return err
		}
		activated, err := activate(ctx, tx, g.ID)
		if errors.Is(err, goals.ErrFull) {
			return nil
		}
		g = activated
		return err
	})
	return g, err
}

// Activate makes the Goal active in one step with Parking another, park, or
// none when it is 0. It is ErrFull, changing nothing, when that leaves no
// place free. A Goal already active stays as it is and nothing is Parked, so
// a second tap is harmless.
func (r *GoalRepo) Activate(ctx context.Context, id, park int64) error {
	return r.change(ctx, func(tx pgx.Tx) error {
		var active bool
		err := tx.QueryRow(ctx, `SELECT active_slot IS NOT NULL FROM goals WHERE id = $1`, id).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			return goals.ErrNotFound
		}
		if err != nil || active {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE goals SET active_slot = NULL WHERE id = $1`, park); err != nil {
			return err
		}
		_, err = activate(ctx, tx, id)
		return err
	})
}

// Park keeps the Goal for later, affecting nothing.
func (r *GoalRepo) Park(ctx context.Context, id int64) error {
	return r.one(ctx, `UPDATE goals SET active_slot = NULL WHERE id = $1`, id)
}

// Reword replaces the Goal's text; it stays active or Parked.
func (r *GoalRepo) Reword(ctx context.Context, id int64, text goals.Text) error {
	return r.one(ctx, `UPDATE goals SET title = $2, why = $3 WHERE id = $1`, id, text.Title, text.Why)
}

// Remove deletes the Goal.
func (r *GoalRepo) Remove(ctx context.Context, id int64) error {
	return r.one(ctx, `DELETE FROM goals WHERE id = $1`, id)
}

// activate gives the Goal the lowest free slot, or is ErrFull.
func activate(ctx context.Context, tx pgx.Tx, id int64) (goals.Goal, error) {
	rows, err := tx.Query(ctx, `
		UPDATE goals SET active_slot = free.slot, activated_at = clock_timestamp()
		FROM (SELECT MIN(s) AS slot FROM generate_series(1, $2::int) s
		      WHERE NOT EXISTS (SELECT 1 FROM goals g WHERE g.active_slot = s)) free
		WHERE goals.id = $1 AND free.slot IS NOT NULL
		RETURNING `+goalColumns, id, goals.MaxActive)
	if err != nil {
		return goals.Goal{}, err
	}
	g, err := pgx.CollectExactlyOneRow(rows, scanGoal)
	if errors.Is(err, pgx.ErrNoRows) {
		return goals.Goal{}, goals.ErrFull
	}
	return g, err
}

// change runs fn in a transaction that has the table's writes to itself, so
// two changes at once never pick the same free slot.
func (r *GoalRepo) change(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := r.db.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `LOCK TABLE goals IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// one runs a statement on one Goal: ErrNotFound when it changed no row.
func (r *GoalRepo) one(ctx context.Context, sql string, args ...any) error {
	tag, err := r.db.pool.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return goals.ErrNotFound
	}
	return err
}
