package evidence

import (
	"errors"
	"net"
	"net/http"
	"net/url"

	"github.com/jackc/pgx/v5/pgconn"
)

// Cause says what failed. It comes from the type of the error or the place it
// happened, never from its text.
type Cause string

const (
	// Own: the app's own code did something wrong.
	Own Cause = "own"
	// Dependency: something outside the code failed, a missing or wrong
	// setting included.
	Dependency Cause = "dependency"
	// Unknown: the code can't tell. It is the default.
	Unknown Cause = "unknown"
)

// Mark gives err a code of its own and its cause, which win over those of the
// place that handles it. It changes neither err's text nor what errors.Is
// and As find. A blank cause leaves it to err's type. nil stays nil.
func Mark(err error, code Code, cause Cause) error {
	if err == nil {
		return nil
	}
	return &marked{err: err, code: code, cause: cause}
}

// MarkDefault is Mark for an err that has no code of its own yet.
func MarkDefault(err error, code Code, cause Cause) error {
	if own, _ := classify(err); own != (Code{}) {
		return err
	}
	return Mark(err, code, cause)
}

// Kind is what err is, in the words of the closed lists: its code, blank when
// it has none, and its cause. It is for a log line that must not have err's
// text, which can repeat what someone saved or a model answered.
func Kind(err error) (code string, cause Cause) {
	c, cause := classify(err)
	return c.name, cause
}

// WithCause gives err a cause where only the place it comes from can tell.
func WithCause(err error, cause Cause) error { return Mark(err, Code{}, cause) }

// FromStatus gives err the cause an HTTP status names: the other side is
// broken, busy or refuses the credentials. Any other refusal may be the
// request's fault or not.
func FromStatus(err error, status int) error {
	switch {
	case status >= 500,
		status == http.StatusUnauthorized, status == http.StatusPaymentRequired, status == http.StatusForbidden,
		status == http.StatusRequestTimeout, status == http.StatusTooManyRequests:
		return WithCause(err, Dependency)
	}
	return WithCause(err, Unknown)
}

type marked struct {
	err   error
	code  Code
	cause Cause
}

func (m *marked) Error() string { return m.err.Error() }
func (m *marked) Unwrap() error { return m.err }

// classify is the code err brings, if any, and its cause. The outermost mark
// wins, for each of the two.
func classify(err error) (Code, Cause) {
	var code Code
	var cause Cause
	for rest := err; ; {
		var m *marked
		if !errors.As(rest, &m) {
			break
		}
		if code == (Code{}) {
			code = m.code
		}
		if cause == "" {
			cause = m.cause
		}
		rest = m.err
	}
	if code != (Code{}) && cause != "" {
		return code, cause
	}
	typeCode, typeCause := byType(err)
	if code == (Code{}) && cause == "" {
		code = typeCode
	}
	if cause == "" {
		cause = typeCause
	}
	return code, cause
}

func byType(err error) (Code, Cause) {
	var (
		pg        *pgconn.PgError
		pgConnect *pgconn.ConnectError
		pgConfig  *pgconn.ParseConfigError
		request   *url.Error
		network   *net.OpError
		lookup    *net.DNSError
	)
	switch {
	case errors.As(err, &pg):
		return byState(pg.Code)
	case errors.As(err, &pgConnect), errors.As(err, &pgConfig):
		return DatabaseUnavailable, Dependency
	case errors.As(err, &request):
		// url.Parse returns this type as well, for an address no one called.
		if request.Op == "parse" {
			return Code{}, Unknown
		}
		return Code{}, Dependency
	case errors.As(err, &network), errors.As(err, &lookup):
		return Code{}, Dependency
	}
	return Code{}, Unknown
}

// byState reads a Postgres error code (SQLSTATE), whose first two characters
// are its class.
func byState(state string) (Code, Cause) {
	switch state {
	case "57014": // a statement cancelled, by a timeout or by us
		return Code{}, Unknown
	case "42501": // the database user may not do this: a setting
		return Code{}, Dependency
	}
	if len(state) < 2 {
		return Code{}, Unknown
	}
	switch state[:2] {
	case "08", // connection
		"28", // login refused
		"3D", // no such database
		"53", // out of disk, memory or connections
		"57", // shutting down or starting
		"58": // I/O on its side
		return DatabaseUnavailable, Dependency
	case "42": // a query it can't run: syntax, a missing table or column
		return Code{}, Own
	}
	// Constraint and data errors stay unknown: the input or the query may be
	// at fault.
	return Code{}, Unknown
}
