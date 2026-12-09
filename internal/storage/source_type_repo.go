package storage

import (
	"context"

	"github.com/felipeafreitas/agregado/internal/sources"
)

// SourceTypeRepo keeps the reader's Source types (source_types, 000028).
type SourceTypeRepo struct{ db *DB }

func NewSourceTypeRepo(db *DB) *SourceTypeRepo { return &SourceTypeRepo{db: db} }

func (r *SourceTypeRepo) Types(ctx context.Context) ([]sources.Typed, error) {
	rows, err := r.db.pool.Query(ctx, `SELECT source_id, type, title FROM source_types ORDER BY source_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sources.Typed
	for rows.Next() {
		var t sources.Typed
		var typ string
		if err := rows.Scan(&t.ID, &typ, &t.Title); err != nil {
			return nil, err
		}
		t.Type = sources.Type(typ)
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetType stores typed, replacing an earlier type for the same Source. An
// empty title keeps the one already stored.
func (r *SourceTypeRepo) SetType(ctx context.Context, typed sources.Typed) error {
	_, err := r.db.pool.Exec(ctx, `
		INSERT INTO source_types (source_id, type, title) VALUES ($1, $2, $3)
		ON CONFLICT (source_id) DO UPDATE
		SET type = EXCLUDED.type,
		    title = COALESCE(NULLIF(EXCLUDED.title, ''), source_types.title),
		    updated_at = NOW()`, typed.ID, string(typed.Type), typed.Title)
	return err
}
