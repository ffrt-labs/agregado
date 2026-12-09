package storage

import (
	"context"

	"github.com/felipeafreitas/agregado/internal/pwa"
)

// SearchRepo reads past Editions for search and read state (#258). It
// reads only Agregado's own tables: Bookmarks live in the Bookmarker and
// are never searched (CONTEXT.md: "Retrieval is preserved, not built").
type SearchRepo struct{ db *DB }

func NewSearchRepo(db *DB) *SearchRepo { return &SearchRepo{db: db} }

// Read is which of ids, Article or Story ids, have a first Open
// (article_index.opened_at, stories.opened_at). Ids are compared as text,
// so an id that is not a uuid matches nothing rather than failing.
func (r *SearchRepo) Read(ctx context.Context, ids []string) (map[string]bool, error) {
	rows, err := r.db.pool.Query(ctx, `
		SELECT id::text FROM article_index WHERE id::text = ANY($1::text[]) AND opened_at IS NOT NULL
		UNION
		SELECT id::text FROM stories WHERE id::text = ANY($1::text[]) AND opened_at IS NOT NULL`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

var _ pwa.ReadState = (*SearchRepo)(nil)
