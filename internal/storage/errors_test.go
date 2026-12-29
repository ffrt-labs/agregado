package storage

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/felipeafreitas/agregado/internal/preferenceexport"
)

func TestOnlyAnUnknownIDIsNotFound(t *testing.T) {
	for _, err := range []error{pgx.ErrNoRows, &pgconn.PgError{Code: "22P02"}, &pgconn.PgError{Code: "23503"}} {
		if !errors.Is(orNotFound(err), preferenceexport.ErrNotFound) {
			t.Errorf("%v is not ErrNotFound", err)
		}
	}
	for _, err := range []error{nil, &pgconn.PgError{Code: "42P01"}, errors.New("conn closed")} {
		if orNotFound(err) != err {
			t.Errorf("%v became %v", err, orNotFound(err))
		}
	}
}
