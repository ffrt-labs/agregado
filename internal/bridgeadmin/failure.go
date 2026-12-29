package bridgeadmin

import (
	"context"
	"errors"
	"net/http"

	"github.com/felipeafreitas/agregado/internal/evidence"
)

// seeLog stands on a page where the failing system's own words would, which
// go to the log only.
const seeLog = "see the log"

// errInput is a problem with what the owner typed: 422 and the form again.
type errInput struct{ msg string }

func (e errInput) Error() string { return e.msg }

// stepError is a failed call to one of the app's systems. what and note are
// the app's own words, for the page (shown); err is for the log, nil when what
// says it all.
type stepError struct {
	what string
	err  error
	note string
}

// failedStep says what failed and, in note, what state that leaves things in.
func failedStep(what string, err error, note string) error {
	return &stepError{what: what, err: err, note: note}
}

// withNote adds note to a failedStep that had none.
func withNote(err error, note string) error {
	var step *stepError
	if errors.As(err, &step) {
		return failedStep(step.what, step.err, note)
	}
	return err
}

func (e *stepError) say(why string) string {
	said := e.what
	if e.err != nil {
		said += ": " + why
	}
	if e.note != "" {
		said += ". " + e.note
	}
	return said
}

func (e *stepError) Error() string {
	if e.err == nil {
		return e.say("")
	}
	return e.say(e.err.Error())
}
func (e *stepError) Unwrap() error { return e.err }

// shown is what a page says of err.
func shown(err error) string {
	var input errInput
	var step *stepError
	switch {
	case errors.As(err, &input):
		return input.msg
	case errors.As(err, &step):
		return step.say(seeLog)
	}
	return "it failed: " + seeLog
}

// failureStatus is the status a failed action answers with: 422 for what the
// owner typed (errInput), else 502, since every other failure is one of the
// app's systems. Those are recorded, as the caller's; input mistakes are not.
func failureStatus(ctx context.Context, err error, action, alias string) int {
	evidence.Helper()
	var input errInput
	if errors.As(err, &input) {
		return http.StatusUnprocessableEntity
	}
	evidence.Error(ctx, evidence.Failure{Code: evidence.NewslettersChangeFailed, Msg: action + " newsletter source failed", Err: err},
		"component", "bridge-admin", "alias", alias)
	return http.StatusBadGateway
}
