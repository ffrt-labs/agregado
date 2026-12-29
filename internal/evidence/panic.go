package evidence

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"strings"
)

// stackKey is the field beside the group that says how a panic got there.
const stackKey = "stack"

// Recover turns a handler's panic into one record and a 500, in place of
// chi's Recoverer, which prints several lines of plain text. It goes outside
// every route.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), scopeKey{}, &scope{}))
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v) // how a handler asks net/http to drop the connection
			}
			writePanic(r.Context(), v)
			if r.Header.Get("Connection") != "Upgrade" {
				w.WriteHeader(http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ExitOnPanic is for the goroutines Recover can't cover, main's included:
// `defer evidence.ExitOnPanic(ctx)`, as the last of their defers so it runs
// first. The process still ends with status 2, as after any panic, but it
// says so in a record instead of plain text.
func ExitOnPanic(ctx context.Context) {
	if v := recover(); v != nil {
		writePanic(ctx, v)
		os.Exit(2)
	}
}

// writePanic is called by the function that recovered, while the stack that
// panicked is still there.
func writePanic(ctx context.Context, v any) {
	pcs := make([]uintptr, 64)
	pcs = belowPanic(pcs[:runtime.Callers(2, pcs)])
	file, function := place(pcs)
	emit(ctx, slog.LevelError, "panic", errors.New(fmt.Sprint(v)), group{
		kind: "error", surface: "server", code: Panic.name, cause: Own, op: opOf(ctx).name, file: file, function: function,
	}, []any{"component", "app", stackKey, stack(pcs)})
}

// belowPanic drops the deferred functions that run on top of the panic. pcs
// are return addresses, one per physical frame, and gopanic is never inlined.
func belowPanic(pcs []uintptr) []uintptr {
	for i, pc := range pcs {
		if f := runtime.FuncForPC(pc - 1); f != nil && f.Name() == "runtime.gopanic" {
			return pcs[i+1:]
		}
	}
	return pcs
}

// stack is one frame per line: function, file and line. Unlike the group, it
// says where in the file.
func stack(pcs []uintptr) string {
	var b strings.Builder
	frames := runtime.CallersFrames(pcs)
	for {
		frame, more := frames.Next()
		if frame.Function != "" {
			file, _ := inRepo(frame.File)
			fmt.Fprintf(&b, "%s %s:%d\n", frame.Function, file, frame.Line)
		}
		if !more {
			return clip(b.String(), maxStack, maxStackBytes)
		}
	}
}
