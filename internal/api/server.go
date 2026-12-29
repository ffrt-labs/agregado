package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/logging"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/preferences"
	"github.com/felipeafreitas/agregado/internal/storage"
	"github.com/felipeafreitas/agregado/internal/telemetry"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Server struct {
	db         interface{ Ping(context.Context) error }
	httpServer *http.Server
	devSafe    bool
}

// SetDevSafe marks this server dev-safe: /health then carries
// "dev_safe": true, the signal the seed requires before it posts (#262).
// main sets it only when DEV_SAFE is on and every model route is fake.
func (s *Server) SetDevSafe(on bool) { s.devSafe = on }

func NewServer(db *storage.DB, articleIndexHandler *articleindex.Handler, digestArtifactHandler *digestartifact.Handler, preferenceExportHandler *preferenceexport.Handler, articleIndexOpenHandler *preferenceexport.OpenHandler, preferencesHandler *preferences.Handler, goalsHandler *goals.Handler, eveningHandler *eveningset.Handler, scores telemetry.ScoreSink, web func(chi.Router)) *Server {
	r := chi.NewRouter()
	r.Use(
		middleware.RequestID,
		logging.Access,
		evidence.Recover,
	)

	httpServer := http.Server{
		Handler: r,
	}

	articleRepo := storage.NewArticleRepo(db)
	explicitFeedbackRepo := storage.NewExplicitFeedbackRepo(db)
	articlesHandler := NewArticleHandler(articleRepo)
	explicitFeedbackHandler := NewExplicitFeedbackHandler(explicitFeedbackRepo, explicitFeedbackRepo, scores)

	s := &Server{
		db:         db,
		httpServer: &httpServer,
	}

	r.Get("/health", s.healthHandler)
	r.Get("/health/db", s.dbHealthHandler)
	if articleIndexHandler != nil {
		r.Post("/api/private/articles/enrich", articleIndexHandler.Handle)
	}
	if digestArtifactHandler != nil {
		r.Post("/api/private/digests", digestArtifactHandler.Handle)
		r.Post("/api/private/digests/{date}", digestArtifactHandler.Handle)
	}
	if preferenceExportHandler != nil {
		r.Get("/api/private/preferences/signals", preferenceExportHandler.Handle)
	}
	if preferencesHandler != nil {
		r.Get("/api/private/preferences", preferencesHandler.Get)
		r.Put("/api/private/preferences", preferencesHandler.Put)
		r.Post("/api/private/preferences/regenerate", preferencesHandler.Regenerate)
	}

	if goalsHandler != nil {
		r.Get("/api/private/goals", goalsHandler.Get)
	}

	if eveningHandler != nil {
		r.Post("/api/private/evening/notification", eveningHandler.Claim)
		r.Post("/api/private/evening/notification/{evening}/sent", eveningHandler.Sent)
	}

	if articleIndexOpenHandler != nil {
		r.Get("/r/{id}", articleIndexOpenHandler.HandleOr(articlesHandler.Open))
	} else {
		r.Get("/r/{id}", articlesHandler.Open)
	}
	r.Get("/f/{id}/{vote}", explicitFeedbackHandler.Handle)

	// The PWA (#252): Edition, Article pages, Settings, manifest and service
	// worker. Tailnet-only like /r and /f (ADR-0008).
	if web != nil {
		web(r)
	}

	return s
}

func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	body := map[string]any{"status": "ok"}
	if s.devSafe {
		body["dev_safe"] = true
	}
	json.NewEncoder(w).Encode(body)
}

func (s *Server) dbHealthHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	err := s.db.Ping(ctx)

	if err == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}

	evidence.Error(ctx, evidence.Failure{Code: evidence.DatabaseUnavailable, Cause: evidence.Dependency, Msg: "health: the database does not answer", Err: err}, "component", "api")
	writeError(w, http.StatusServiceUnavailable, "the database does not answer")
}

// ErrNotServing wraps what stopped the server before ctx ended, such as a
// port that is taken.
var ErrNotServing = errors.New("http server stopped")

// Start serves on port until ctx ends, then gives open requests five seconds
// to finish. It returns early, with ErrNotServing, when it can't listen: a
// process that waits on with nothing listening looks alive and isn't.
func (s *Server) Start(ctx context.Context, port string) error {
	s.httpServer.Addr = fmt.Sprintf(":%s", port)

	stopped := make(chan error, 1)
	go func() { stopped <- s.httpServer.ListenAndServe() }()

	select {
	case err := <-stopped:
		return fmt.Errorf("%w: %w", ErrNotServing, err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.httpServer.Shutdown(shutdownCtx)
}
