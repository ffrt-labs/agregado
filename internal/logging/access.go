package logging

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

// Access logs each request as one INFO line once it is answered, in place of
// chi's Logger, whose lines are plain text. The query string is left out:
// /search?q= holds what the reader looked for.
func Access(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			status := ww.Status()
			if status == 0 { // net/http sends it for a handler that wrote nothing
				status = http.StatusOK
			}
			slog.InfoContext(r.Context(), "http request", "component", "http", "method", r.Method, "path", r.URL.Path,
				"status", status, "bytes", ww.BytesWritten(), "duration_ms", time.Since(start).Milliseconds(),
				"request_id", middleware.GetReqID(r.Context()))
		}()
		next.ServeHTTP(ww, r)
	})
}
