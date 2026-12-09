package storage

import (
	"context"
	"errors"

	"github.com/felipeafreitas/agregado/internal/preferences"
	"github.com/jackc/pgx/v5"
)

// PreferenceProfileRepo keeps every accepted version of PREFERENCES.md; the
// newest row is the profile in force.
type PreferenceProfileRepo struct{ db *DB }

func NewPreferenceProfileRepo(db *DB) *PreferenceProfileRepo { return &PreferenceProfileRepo{db: db} }

func (r *PreferenceProfileRepo) Current(ctx context.Context) (string, error) {
	var content string
	err := r.db.pool.QueryRow(ctx, `SELECT content FROM preference_profiles ORDER BY id DESC LIMIT 1`).Scan(&content)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", preferences.ErrNoProfile
	}
	return content, err
}

// Versions returns up to limit versions, newest first.
func (r *PreferenceProfileRepo) Versions(ctx context.Context, limit int) ([]preferences.Version, error) {
	rows, err := r.db.pool.Query(ctx, `SELECT id, content, source, created_at FROM preference_profiles ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []preferences.Version
	for rows.Next() {
		var v preferences.Version
		if err := rows.Scan(&v.ID, &v.Content, &v.Source, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Version returns one version, or preferences.ErrNoVersion.
func (r *PreferenceProfileRepo) Version(ctx context.Context, id int64) (preferences.Version, error) {
	var v preferences.Version
	err := r.db.pool.QueryRow(ctx, `SELECT id, content, source, created_at FROM preference_profiles WHERE id = $1`, id).
		Scan(&v.ID, &v.Content, &v.Source, &v.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return preferences.Version{}, preferences.ErrNoVersion
	}
	return v, err
}

// Save inserts text unless it equals the newest version, so saving an
// unchanged profile (or restoring the current one) adds no row.
func (r *PreferenceProfileRepo) Save(ctx context.Context, text, source string) (bool, error) {
	tag, err := r.db.pool.Exec(ctx, `
		INSERT INTO preference_profiles (content, source)
		SELECT $1, $2
		WHERE $1 IS DISTINCT FROM (SELECT content FROM preference_profiles ORDER BY id DESC LIMIT 1)`, text, source)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
