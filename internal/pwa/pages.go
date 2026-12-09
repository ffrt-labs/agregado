package pwa

import (
	"bytes"
	"embed"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
)

//go:embed templates/*.html
var templateFS embed.FS

var templates = template.Must(template.New("").ParseFS(templateFS, "templates/*.html"))

// itemView is an Edition item or an Article page's header.
type itemView struct {
	ID, Title, Host string
	Tags            []string
	Score           int
	Exploration     bool
	Claims          []string
	// IsStory items link to their Story page and show their Coverage.
	IsStory  bool
	Coverage int
}

type editionView struct {
	Found                         bool
	Date                          time.Time
	SelectedCount, CandidateCount int
	Items                         []itemView
}

// edition shows the newest Digest as stored: no recompute, no model call.
// Viewing it records nothing; Opens are on Article pages.
func (a *App) edition(w http.ResponseWriter, r *http.Request) {
	artifact, found, err := a.Editions.Latest(r.Context())
	if err != nil {
		a.fail(w, "load Edition", err)
		return
	}
	view := editionView{Found: found}
	if found {
		view.Date, view.SelectedCount, view.CandidateCount = artifact.Date, artifact.SelectedCount, artifact.CandidateCount
		for _, item := range artifact.Items {
			view.Items = append(view.Items, itemView{
				ID: item.ID, Title: item.Title, Host: digestartifact.Host(item.CanonicalURL, item.Author),
				Tags: item.Topics, Score: item.Score, Exploration: item.Exploration,
				Claims:  digestartifact.Claims(item.Summary),
				IsStory: item.IsStory(), Coverage: item.Coverage,
			})
		}
	}
	a.render(w, http.StatusOK, "edition.html", view)
}

func (a *App) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, name, data); err != nil {
		slog.Error("pwa: render failed", "component", "pwa", "template", name, "err", err)
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func logWarn(what, id string, err error) {
	slog.Warn("pwa: "+what+" failed", "component", "pwa", "article_id", id, "err", err)
}

func (a *App) fail(w http.ResponseWriter, what string, err error) {
	slog.Error("pwa: "+what+" failed", "component", "pwa", "err", err)
	a.render(w, http.StatusInternalServerError, "error.html", "Could not "+what+".")
}
