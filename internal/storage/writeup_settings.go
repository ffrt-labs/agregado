package storage

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/felipeafreitas/agregado/internal/writeups"
)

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
	raw, err := json.Marshal(sections)
	if err != nil {
		return err
	}
	_, err = r.db.pool.Exec(ctx, `
		INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, writeUpSectionsKey, raw)
	return err
}
