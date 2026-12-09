package pwa

import (
	"bytes"
	"context"
	"embed"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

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
	// Href is a Story's page in this Edition, showing the Write-up the
	// email quoted (#256).
	Href string
	// MatchesInterests marks a Headline that also qualified for For you.
	MatchesInterests bool
	// UpdateHref is, for a continuation, the earlier Story's page (#257).
	UpdateHref string
	// Read marks an item opened on any Edition's page (#258).
	Read bool
}

type editionView struct {
	Found                         bool
	Date                          time.Time
	SelectedCount, CandidateCount int
	// Headlines and ForYou are the Digest's sections (#255); an Edition
	// saved before Headlines has only For you.
	Headlines, ForYou []itemView
}

// edition shows the newest Digest as stored: no recompute, no model call.
// Viewing it records nothing; Opens are on Article pages.
func (a *App) edition(w http.ResponseWriter, r *http.Request) {
	artifact, found, err := a.Editions.Latest(r.Context())
	if err != nil {
		a.fail(w, "load Edition", err)
		return
	}
	a.showEdition(w, r, artifact, found)
}

// pastEdition is the Edition of one date, rendered from its stored
// selection like today's (#258). Editions saved before Stories have only
// Articles, and show them.
func (a *App) pastEdition(w http.ResponseWriter, r *http.Request) {
	day, err := time.Parse("2006-01-02", chi.URLParam(r, "date"))
	if err != nil {
		a.notFound(w)
		return
	}
	artifact, found, err := a.Editions.Find(r.Context(), day)
	if err != nil {
		a.fail(w, "load the Edition", err)
		return
	}
	if !found {
		a.notFound(w)
		return
	}
	a.showEdition(w, r, artifact, true)
}

type editionsView struct {
	Editions []EditionEntry
}

// editions lists every persisted Edition, newest first.
func (a *App) editions(w http.ResponseWriter, r *http.Request) {
	list, err := a.Editions.List(r.Context())
	if err != nil {
		a.fail(w, "list the Editions", err)
		return
	}
	a.render(w, http.StatusOK, "editions.html", editionsView{Editions: list})
}

func (a *App) showEdition(w http.ResponseWriter, r *http.Request, artifact digestartifact.Artifact, found bool) {
	view := editionView{Found: found}
	if found {
		view.Date, view.SelectedCount, view.CandidateCount = artifact.Date, artifact.SelectedCount, artifact.CandidateCount
		ids := make([]string, 0, len(artifact.Items))
		for _, item := range artifact.Items {
			ids = append(ids, item.ID)
		}
		read := a.read(r.Context(), ids)
		for _, item := range artifact.Items {
			v := itemView{
				ID: item.ID, Title: item.Title, Host: digestartifact.Host(item.CanonicalURL, item.Author),
				Tags: item.Topics, Score: item.Score, Exploration: item.Exploration,
				Claims:  digestartifact.Claims(item.Summary),
				IsStory: item.IsStory(), Coverage: item.Coverage, MatchesInterests: item.MatchesInterests,
				Read: read[item.ID],
			}
			if item.IsStory() {
				v.Href = digestartifact.EditionStoryPath(artifact.Date, item.ID)
			}
			if item.UpdateURL != "" {
				v.UpdateHref = pagePath(item.UpdateURL)
			}
			if item.Lede != "" {
				// As in the email: a Story's line is its Write-up's lede.
				v.Claims = []string{item.Lede}
			}
			if item.InHeadlines() {
				view.Headlines = append(view.Headlines, v)
			} else {
				view.ForYou = append(view.ForYou, v)
			}
		}
	}
	a.render(w, http.StatusOK, "edition.html", view)
}

// read is which of ids have been opened. Read state is a hint: when it
// cannot be read, every item shows unread.
func (a *App) read(ctx context.Context, ids []string) map[string]bool {
	if a.ReadState == nil || len(ids) == 0 {
		return nil
	}
	read, err := a.ReadState.Read(ctx, ids)
	if err != nil {
		slog.Warn("pwa: load read state failed", "component", "pwa", "err", err)
		return nil
	}
	return read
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
