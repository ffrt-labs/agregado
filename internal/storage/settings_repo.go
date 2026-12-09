package storage

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// SettingsRepo keeps the reader's settings (settings, 000029).
type SettingsRepo struct{ db *DB }

func NewSettingsRepo(db *DB) *SettingsRepo { return &SettingsRepo{db: db} }

// set stores each key's value as JSON, all in one transaction.
func (r *SettingsRepo) set(ctx context.Context, values map[string]any) error {
	tx, err := r.db.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for key, value := range values {
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, key, raw); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

const minCoverageKey = "story_min_coverage"

// MinCoverage is the minimum Coverage for a Story, the default when unset.
func (r *SettingsRepo) MinCoverage(ctx context.Context) (int, error) {
	var n int
	err := r.db.pool.QueryRow(ctx, `SELECT (value #>> '{}')::int FROM settings WHERE key = $1`, minCoverageKey).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return stories.DefaultMinCoverage, nil
	}
	return n, err
}

func (r *SettingsRepo) SetMinCoverage(ctx context.Context, n int) error {
	return r.set(ctx, map[string]any{minCoverageKey: n})
}

// The Headlines settings (#255), each its own key; a missing key reads 0,
// which digestartifact.HeadlineRules takes as its default.
const (
	headlinesMinCoverageKey = "headlines_min_coverage"
	headlinesSizeKey        = "headlines_size"
	headlinesPerTagKey      = "headlines_per_tag"
)

// HeadlineRules are the stored Headlines settings, defaults where unset.
func (r *SettingsRepo) HeadlineRules(ctx context.Context) (digestartifact.HeadlineRules, error) {
	rows, err := r.db.pool.Query(ctx, `SELECT key, (value #>> '{}')::int FROM settings WHERE key = ANY($1::text[])`,
		[]string{headlinesMinCoverageKey, headlinesSizeKey, headlinesPerTagKey})
	if err != nil {
		return digestartifact.HeadlineRules{}, err
	}
	defer rows.Close()
	var rules digestartifact.HeadlineRules
	for rows.Next() {
		var key string
		var n int
		if err := rows.Scan(&key, &n); err != nil {
			return digestartifact.HeadlineRules{}, err
		}
		switch key {
		case headlinesMinCoverageKey:
			rules.MinCoverage = n
		case headlinesSizeKey:
			rules.Size = n
		case headlinesPerTagKey:
			rules.PerTag = n
		}
	}
	if err := rows.Err(); err != nil {
		return digestartifact.HeadlineRules{}, err
	}
	return rules.OrDefaults(), nil
}

// SetHeadlineRules stores all three Headlines settings at once.
func (r *SettingsRepo) SetHeadlineRules(ctx context.Context, rules digestartifact.HeadlineRules) error {
	return r.set(ctx, map[string]any{
		headlinesMinCoverageKey: rules.MinCoverage, headlinesSizeKey: rules.Size, headlinesPerTagKey: rules.PerTag,
	})
}

// writeUpSectionsKey holds the Story page's sections to show, in order, as
// a JSON array of names (#256).
const writeUpSectionsKey = "writeup_sections"

// WriteUpSections are the stored sections, or every section when unset or
// no longer valid.
func (r *SettingsRepo) WriteUpSections(ctx context.Context) ([]string, error) {
	var raw []byte
	err := r.db.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, writeUpSectionsKey).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return writeups.DefaultSections, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return writeups.DefaultSections, nil
	}
	sections, err := writeups.ParseSections(names)
	if err != nil {
		return writeups.DefaultSections, nil
	}
	return sections, nil
}

func (r *SettingsRepo) SetWriteUpSections(ctx context.Context, sections []string) error {
	return r.set(ctx, map[string]any{writeUpSectionsKey: sections})
}
