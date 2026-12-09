package storage

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/writeups"
)

// WriteUpRepo keeps each Edition's Write-ups (edition_writeups, 000032).
// Rows are inserted once and never updated.
type WriteUpRepo struct{ db *DB }

func NewWriteUpRepo(db *DB) *WriteUpRepo { return &WriteUpRepo{db: db} }

// WriteUps are the Write-ups saved for day, by Story id.
func (r *WriteUpRepo) WriteUps(ctx context.Context, day time.Time) (map[string]writeups.WriteUp, error) {
	rows, err := r.db.pool.Query(ctx, `SELECT writeup FROM edition_writeups WHERE digest_date = $1`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]writeups.WriteUp{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var w writeups.WriteUp
		if err := json.Unmarshal(raw, &w); err != nil {
			return nil, err
		}
		out[w.StoryID] = w
	}
	return out, rows.Err()
}

// SaveWriteUp inserts w for day unless one is saved already, and returns
// the saved one either way: the first build to save it wins.
func (r *WriteUpRepo) SaveWriteUp(ctx context.Context, day time.Time, w writeups.WriteUp) (writeups.WriteUp, error) {
	raw, err := json.Marshal(w)
	if err != nil {
		return writeups.WriteUp{}, err
	}
	if _, err := r.db.pool.Exec(ctx, `
		INSERT INTO edition_writeups (digest_date, story_id, writeup) VALUES ($1, $2, $3)
		ON CONFLICT (digest_date, story_id) DO NOTHING`, day, w.StoryID, raw); err != nil {
		return writeups.WriteUp{}, err
	}
	saved, found, err := r.WriteUp(ctx, day, w.StoryID)
	if err == nil && !found {
		return w, nil
	}
	return saved, err
}

// WriteUp is the Story's Write-up in the Edition of day.
func (r *WriteUpRepo) WriteUp(ctx context.Context, day time.Time, storyID string) (writeups.WriteUp, bool, error) {
	return r.one(ctx, `WHERE digest_date = $1 AND story_id = $2`, day, storyID)
}

// LatestWriteUp is the Story's newest Write-up in a saved Edition, for its
// undated page.
func (r *WriteUpRepo) LatestWriteUp(ctx context.Context, storyID string) (writeups.WriteUp, time.Time, bool, error) {
	var raw []byte
	var day time.Time
	err := r.db.pool.QueryRow(ctx, `
		SELECT w.writeup, w.digest_date FROM edition_writeups w
		JOIN digest_artifacts d ON d.digest_date = w.digest_date
		WHERE w.story_id = $1 ORDER BY w.digest_date DESC LIMIT 1`, storyID).Scan(&raw, &day)
	if errors.Is(err, pgx.ErrNoRows) {
		return writeups.WriteUp{}, time.Time{}, false, nil
	}
	if err != nil {
		return writeups.WriteUp{}, time.Time{}, false, err
	}
	var w writeups.WriteUp
	err = json.Unmarshal(raw, &w)
	return w, day, err == nil, err
}

func (r *WriteUpRepo) one(ctx context.Context, clause string, args ...any) (writeups.WriteUp, bool, error) {
	var raw []byte
	err := r.db.pool.QueryRow(ctx, `SELECT writeup FROM edition_writeups `+clause, args...).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return writeups.WriteUp{}, false, nil
	}
	if err != nil {
		return writeups.WriteUp{}, false, err
	}
	var w writeups.WriteUp
	err = json.Unmarshal(raw, &w)
	return w, err == nil, err
}
