package pwa

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/telemetry"
)

// uuidPattern matches an Article Index id. Anything else is not an Article,
// and never reaches Postgres as a malformed uuid.
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type articleView struct {
	itemView
	CanonicalURL, Vote string
}

// article shows one Article and records its first Open, as the /r link did
// (CONTEXT.md: Open). A request from the service worker's pre-cache, or a
// browser prefetch, is not an Open.
func (a *App) article(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !uuidPattern.MatchString(id) {
		a.notFound(w)
		return
	}
	article, err := a.Articles.Article(r.Context(), id)
	if errors.Is(err, preferenceexport.ErrNotFound) {
		a.notFound(w)
		return
	}
	if err != nil {
		a.fail(w, r, evidence.PWALoadFailed, "load the Article", err)
		return
	}
	if !prefetch(r) {
		a.recordOpen(r, id)
	}
	a.render(w, http.StatusOK, "article.html", articleView{
		itemView: itemView{
			Kind: capitalise(digestartifact.SummaryKind(article.Summary)),
			ID:   article.ID, Title: article.Title, Host: digestartifact.Host(article.CanonicalURL, article.Author),
			Tags: article.Tags, Score: article.Score, Claims: digestartifact.Claims(article.Summary),
		},
		CanonicalURL: article.CanonicalURL, Vote: article.Vote,
	})
}

func prefetch(r *http.Request) bool {
	return r.Header.Get(PrefetchHeader) != "" ||
		strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch") ||
		r.Header.Get("Purpose") == "prefetch"
}

// recordOpen stores the first Open and emits the `opened` score with that
// Open's time, so a repeated Open overwrites it rather than adding one. A
// failure only loses weak evidence, so the page still renders.
func (a *App) recordOpen(r *http.Request, id string) {
	_, firstOpenedAt, err := a.Opens.Open(r.Context(), id)
	if err != nil {
		logWarn("record Open", id, err)
		return
	}
	telemetry.EmitScore(r.Context(), a.Scores, telemetry.BooleanScore(telemetry.ArticleIndexKey(id), preferenceexport.OpenedScore, true, firstOpenedAt))
}

// vote stores the Article's current Vote, as the /f link does, and returns
// to the Article page.
func (a *App) vote(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !uuidPattern.MatchString(id) {
		a.notFound(w)
		return
	}
	vote, ok := parseVote(r.PostFormValue("vote"))
	if !ok {
		http.Error(w, "vote must be up or down", http.StatusBadRequest)
		return
	}
	firstVotedAt, err := a.Votes.SetCurrent(r.Context(), id, string(vote))
	if errors.Is(err, preferenceexport.ErrNotFound) {
		a.notFound(w)
		return
	}
	if err != nil {
		a.fail(w, r, evidence.PWASaveFailed, "record the Vote", err)
		return
	}
	telemetry.EmitScore(r.Context(), a.Scores, telemetry.CategoricalScore(telemetry.ArticleIndexKey(id), telemetry.UserVoteScore, string(vote), firstVotedAt))
	http.Redirect(w, r, "/articles/"+id, http.StatusSeeOther)
}

// sameOrigin guards every POST: the PWA has no accounts or sessions
// (ADR-0008), so a form on another site must not be able to change anything.
// Browsers send Sec-Fetch-Site; Origin is the fallback.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && !fromThisOrigin(r) {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func fromThisOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin":
		return true
	case "":
	default:
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

func (a *App) notFound(w http.ResponseWriter) {
	evidence.Helper()
	a.render(w, http.StatusNotFound, "error.html", "Not found.")
}
