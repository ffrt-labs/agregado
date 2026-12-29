package storage

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/felipeafreitas/agregado/internal/preferenceexport"
)

// orNotFound is preferenceexport.ErrNotFound when err says the id in a query
// is no row's: nothing matched, the id is not a UUID, or a foreign key has
// nothing to point at. Ids come from links, which can be old or mistyped, so
// none of these is a failure. Any other err is returned as it is.
func orNotFound(err error) error {
	const malformed, noReferencedRow = "22P02", "23503"
	var pg *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &pg) && (pg.Code == malformed || pg.Code == noReferencedRow) {
		return preferenceexport.ErrNotFound
	}
	return err
}
