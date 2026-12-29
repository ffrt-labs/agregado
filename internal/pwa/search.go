package pwa

import (
	"context"
	"net/http"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/search"
)

// Searcher finds past Stories and Articles: only what was in an Edition,
// never Bookmarks (#258, CONTEXT.md: "Retrieval is preserved, not built").
type Searcher interface {
	Search(ctx context.Context, query string) (search.Results, error)
}

type resultView struct {
	Href, Title, Date, Line string
	IsStory, Read           bool
}

type searchView struct {
	Query string
	// Searched is false before a query is entered.
	Searched, Off, Semantic bool
	Results                 []resultView
}

// search shows the search form and, for a query, its results: each links
// to its page in its newest Edition. Searching records no Open.
func (a *App) search(w http.ResponseWriter, r *http.Request) {
	view := searchView{Query: search.Normalize(r.URL.Query().Get("q")), Off: a.Search == nil}
	if view.Query == "" || view.Off {
		a.render(w, http.StatusOK, "search.html", view)
		return
	}
	results, err := a.Search.Search(r.Context(), view.Query)
	if err != nil {
		a.fail(w, r, evidence.PWALoadFailed, "search", err)
		return
	}
	view.Searched, view.Semantic = true, results.Semantic
	ids := make([]string, 0, len(results.Hits))
	for _, h := range results.Hits {
		ids = append(ids, h.ID)
	}
	read := a.read(r.Context(), ids)
	for _, h := range results.Hits {
		v := resultView{
			Href: h.Href(), Title: h.Title, Date: h.Date.Format("January 2, 2006"),
			IsStory: h.Kind == search.KindStory, Read: read[h.ID], Line: h.Lede,
		}
		if v.Line == "" {
			if claims := digestartifact.Claims(h.Summary); len(claims) > 0 {
				v.Line = claims[0]
			}
		}
		view.Results = append(view.Results, v)
	}
	a.render(w, http.StatusOK, "search.html", view)
}
