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

// Handlers are what the server answers with. A nil one has no routes, but for
// Opens: /r then records the Opens of the legacy articles only.
type Handlers struct {
	ArticleIndex     *articleindex.Handler
	DigestArtifact   *digestartifact.Handler
	PreferenceExport *preferenceexport.Handler
	Opens            *preferenceexport.OpenHandler
	Preferences      *preferences.Handler
	Goals            *goals.Handler
	Evening          *eveningset.Handler
	// Scores takes the Votes, for telemetry.
	Scores telemetry.ScoreSink
	// Web adds the PWA's routes.
	Web func(chi.Router)
}

func NewServer(db *storage.DB, h Handlers) *Server {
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
	explicitFeedbackHandler := NewExplicitFeedbackHandler(explicitFeedbackRepo, explicitFeedbackRepo, h.Scores)

	s := &Server{
		db:         db,
		httpServer: &httpServer,
	}

	r.Get("/health", s.healthHandler)
	r.Get("/health/db", s.dbHealthHandler)
	if h.ArticleIndex != nil {
		r.Post("/api/private/articles/enrich", h.ArticleIndex.Handle)
	}
	if h.DigestArtifact != nil {
		r.Post("/api/private/digests", h.DigestArtifact.Handle)
		r.Post("/api/private/digests/{date}", h.DigestArtifact.Handle)
	}
	if h.PreferenceExport != nil {
		r.Get("/api/private/preferences/signals", h.PreferenceExport.Handle)
	}
	if h.Preferences != nil {
		r.Get("/api/private/preferences", h.Preferences.Get)
		r.Put("/api/private/preferences", h.Preferences.Put)
		r.Post("/api/private/preferences/regenerate", h.Preferences.Regenerate)
	}

	if h.Goals != nil {
		r.Get("/api/private/goals", h.Goals.Get)
	}

	if h.Evening != nil {
		r.Post("/api/private/evening/notification", h.Evening.Claim)
		r.Post("/api/private/evening/notification/{evening}/sent", h.Evening.Sent)
	}

	if h.Opens != nil {
		r.Get("/r/{id}", h.Opens.HandleOr(articlesHandler.Open))
	} else {
		r.Get("/r/{id}", articlesHandler.Open)
	}
	r.Get("/f/{id}/{vote}", explicitFeedbackHandler.Handle)

	// The PWA (#252): Edition, Article pages, Settings, manifest and service
	// worker. Tailnet-only like /r and /f (ADR-0008).
	if h.Web != nil {
		h.Web(r)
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
