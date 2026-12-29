// Package evidence writes Agregado's Evidence: log lines a program can read,
// saying that something failed (Error) or that a job was done (Heartbeat).
// The format is evidence/v1/README.md, copied from homelab-observability.
//
// It is the only way to log at ERROR (a test in internal/logging says so).
// A record is the ordinary log line plus an "evidence" group; the group is
// built here from closed lists, so nothing an error says can reach it. The
// message and the raw error text stay beside the group, which is private.
package evidence

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/felipeafreitas/agregado/internal/provenance"
)

// app is the repository's name: cmd/agregado and cmd/bridge-admin are one app.
const app = "agregado"

// Failure is one thing that went wrong.
type Failure struct {
	// Code is the place's code. An error that has a code of its own (Mark)
	// is written with that instead.
	Code Code
	// Cause is set where the place of failure settles it. Left blank, the
	// error's type decides, and Unknown is the default.
	Cause Cause
	// Msg is for the owner.
	Msg string
	// Err is the failure itself; its text goes beside the group.
	Err error
}

// Error writes one error record, with the calling function as its place
// (Helper). Call it where the failure is handled, once per failure. attrs are
// slog's key/value pairs, for debugging; "component" is one of them.
//
// A request its client abandoned is no error: when ctx is cancelled and that
// is what failed, an ordinary INFO line is written instead.
func Error(ctx context.Context, f Failure, attrs ...any) {
	if errors.Is(f.Err, context.Canceled) && errors.Is(ctx.Err(), context.Canceled) {
		slog.InfoContext(ctx, clip(f.Msg+": the request was abandoned", maxMsg, maxMsgBytes), append(attrs, "err", f.Err)...)
		return
	}
	code, cause := classify(f.Err)
	if code == (Code{}) {
		code = f.Code
		if f.Cause != "" {
			cause = f.Cause
		}
	}
	file, function := caller()
	emit(ctx, slog.LevelError, f.Msg, f.Err, group{
		kind: "error", surface: "server", code: code.name, cause: cause, op: opOf(ctx).name, file: file, function: function,
	}, attrs)
}

// Heartbeat writes that op did what it was meant to do. Call it after the
// work, not before, and not for a run that should have produced something and
// didn't: its absence is what alerts.
func Heartbeat(ctx context.Context, op Op, msg string, attrs ...any) {
	emit(ctx, slog.LevelInfo, msg, nil, group{kind: "heartbeat", surface: "server", op: op.name}, attrs)
}

// scope is what a request's records share. Recover puts one in the context,
// so that a panic knows the op the handler named further down.
type scope struct{ op Op }

type scopeKey struct{}

// WithOp names the operation ctx belongs to; every record written with it
// carries the op.
func WithOp(ctx context.Context, op Op) context.Context {
	if s, ok := ctx.Value(scopeKey{}).(*scope); ok {
		s.op = op
		return ctx
	}
	return context.WithValue(ctx, scopeKey{}, &scope{op: op})
}

func opOf(ctx context.Context) Op {
	if s, ok := ctx.Value(scopeKey{}).(*scope); ok {
		return s.op
	}
	return Op{}
}

// group is the record's "evidence" object. A blank optional field is left
// out, as the format asks.
type group struct {
	kind, surface, code string
	cause               Cause
	op, file, function  string
}

func (g group) attr() slog.Attr {
	attrs := []any{
		"v", 1, "id", newID(), "kind", g.kind, "app", app,
		"version", orUnset(provenance.Commit()), "install", orUnset(provenance.InstallID()), "surface", g.surface,
	}
	for _, f := range [][2]string{{"code", g.code}, {"cause", string(g.cause)}, {"op", g.op}, {"file", g.file}, {"func", g.function}} {
		if f[1] != "" {
			attrs = append(attrs, f[0], f[1])
		}
	}
	return slog.Group("evidence", attrs...)
}

// emit writes one record. It goes to the handler directly, past its level:
// LOG_LEVEL decides how much an app says, not whether it says it failed.
func emit(ctx context.Context, level slog.Level, msg string, err error, g group, attrs []any) {
	record := slog.NewRecord(time.Now(), level, clip(msg, maxMsg, maxMsgBytes), 0)
	var extra slog.Record
	extra.Add(attrs...)
	extra.Attrs(func(a slog.Attr) bool {
		if a.Value.Kind() == slog.KindString && a.Key != stackKey {
			a.Value = slog.StringValue(clip(a.Value.String(), maxAttrBytes, maxAttrBytes))
		}
		record.AddAttrs(a)
		return true
	})
	if err != nil {
		record.AddAttrs(slog.String("err", clip(err.Error(), maxErr, maxErrBytes)))
	}
	record.AddAttrs(g.attr())
	_ = slog.Default().Handler().Handle(ctx, record)
}

// A line has at most 16 KiB, or Docker splits it. The format's own limits are
// in characters, which JSON can escape to six bytes each, so each part has a
// share in bytes too.
const (
	maxMsg, maxMsgBytes     = 500, 1 << 10
	maxErr, maxErrBytes     = 2000, 6 << 10
	maxAttrBytes            = 512
	maxStack, maxStackBytes = 4 << 10, 4 << 10
)

// clip cuts s to at most runes characters and to size bytes once in JSON.
func clip(s string, runes, size int) string {
	s = strings.ToValidUTF8(s, "�")
	n := 0
	for i, r := range s {
		width := utf8.RuneLen(r)
		switch {
		case r == '"' || r == '\\' || r == '\n' || r == '\t' || r == '\r':
			width = 2
		case r < ' ' || r == ' ' || r == ' ':
			width = 6
		}
		if runes--; runes < 0 || n+width > size {
			return s[:i]
		}
		n += width
	}
	return s
}

func newID() string {
	var b [16]byte
	rand.Read(b[:]) // never fails: crypto/rand ends the process instead
	return hex.EncodeToString(b[:])
}

func orUnset(s string) string {
	if s == "" {
		return "unset"
	}
	return s
}
