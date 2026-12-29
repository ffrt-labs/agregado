package pwa

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
)

// ActionHeader marks an action app.js or sw.js sends for the reader, who has
// moved on to the next item: it is answered without a page.
const ActionHeader = "X-Agregado-Action"

// Evening is the Evening Set (internal/eveningset).
type Evening interface {
	Tonight(ctx context.Context, now time.Time) (eveningset.Tonight, error)
	Copies(ctx context.Context, set eveningset.Set) (map[int]eveningset.Copy, error)
	Shown(ctx context.Context, set eveningset.Set, now time.Time) error
	Act(ctx context.Context, id eveningset.ItemID, action eveningset.Action, now time.Time) error
	Item(ctx context.Context, id eveningset.ItemID) (eveningset.Item, error)
	Takeaway(ctx context.Context, id eveningset.ItemID, text string, now time.Time) error
	Trial(ctx context.Context, now time.Time) (eveningset.Trial, error)
}

type eveningView struct {
	// Status is why there is no set, or Ready.
	Status eveningset.Status
	// Down: Karakeep did not answer, so there is no set, or its items have no
	// copy.
	Down bool
	// Date names the evening, which a page kept offline may be behind on; Key
	// is it in the actions' paths.
	Date, Key string
	// Opens is when tonight's set can be built, "17:00".
	Opens string
	// Items are those still waiting; the page shows the first.
	Items []eveningItem
}

type eveningItem struct {
	eveningset.Item
	Copy eveningset.Copy
	// Claims are up to two of a Discovery's Summary, as the Digest shows them.
	Claims []string
	// Of is how many items the set has.
	Of int
	// Shown is the one item the page starts with.
	Shown bool
	// Action is where its forms post, without the action's name.
	Action string
	// Takeaway is the question after Done, nil for an item that has none.
	Takeaway *takeawayView
}

// showEvening shows tonight's Evening Set, one item at a time (CONTEXT.md:
// Evening Set), and builds it first when it can. Every item is on the page, so
// one visit makes the whole set readable offline. Reading here is not an Open
// and never teaches the profile (ADR-0019).
func (a *App) showEvening(w http.ResponseWriter, r *http.Request) {
	if a.Evening == nil {
		a.render(w, http.StatusOK, "evening.html", eveningView{Status: eveningset.NotSetUp})
		return
	}
	now := a.Now()
	tonight, err := a.Evening.Tonight(r.Context(), now)
	down := errors.Is(err, eveningset.ErrUnavailable)
	if err != nil && !down {
		a.fail(w, r, evidence.PWALoadFailed, "load the Evening Set", err)
		return
	}
	var copies map[int]eveningset.Copy
	if tonight.Status == eveningset.Ready {
		if copies, err = a.Evening.Copies(r.Context(), tonight.Set); err != nil {
			down = true
		}
		if !prefetch(r) {
			if err := a.Evening.Shown(r.Context(), tonight.Set, now); err != nil {
				logWarn("record an opened evening", tonight.Evening.Format(time.DateOnly), err)
			}
		}
	}
	status := http.StatusOK
	if down {
		evidence.Error(r.Context(), evidence.Failure{Code: evidence.PWALoadFailed, Msg: "pwa: Karakeep did not answer the Evening Set", Err: err}, "component", "pwa")
		// The worker keeps only pages that are OK, so a copy it has stays.
		status = http.StatusServiceUnavailable
	}
	a.render(w, status, "evening.html", newEveningView(tonight, copies, a.discoveryClaims(r.Context(), tonight.Set), down))
}

// discoveryClaims are what the stored Summaries say of the Discoveries still
// waiting, by position. Without them the set is as good, so a failure is only
// logged.
func (a *App) discoveryClaims(ctx context.Context, set eveningset.Set) map[int][]string {
	claims := map[int][]string{}
	for _, item := range set.Waiting() {
		if item.Kind != eveningset.Discovery {
			continue
		}
		article, err := a.Articles.Article(ctx, item.Ref)
		if err == nil {
			claims[item.Position] = digestartifact.Claims(article.Summary)
		} else if !errors.Is(err, preferenceexport.ErrNotFound) {
			logWarn("read a Discovery's Summary", item.Ref, err)
		}
	}
	return claims
}

func newEveningView(tonight eveningset.Tonight, copies map[int]eveningset.Copy, claims map[int][]string, down bool) eveningView {
	view := eveningView{Status: tonight.Status, Down: down, Date: tonight.Evening.Format("Monday, January 2"), Key: tonight.Evening.Format(time.DateOnly), Opens: tonight.Opens.Format("15:04")}
	for i, item := range tonight.Set.Waiting() {
		id := eveningset.ItemID{Evening: tonight.Evening, Position: item.Position}
		shown := eveningItem{Item: item, Copy: copies[item.Position], Claims: claims[item.Position], Of: len(tonight.Set.Items), Shown: i == 0, Action: itemPath(id)}
		if item.AsksTakeaway() {
			shown.Takeaway = &takeawayView{Item: item, Hidden: true, Action: takeawayPath(id)}
		}
		view.Items = append(view.Items, shown)
	}
	return view
}

// actOnEvening records Done, Skip or that the original was opened. The path
// names the evening, so an action made offline and sent the next day counts
// for its own; each is safe to send twice.
func (a *App) actOnEvening(w http.ResponseWriter, r *http.Request) {
	id, ok := a.itemOf(w, r)
	if !ok {
		return
	}
	action, ok := eveningset.ParseAction(chi.URLParam(r, "action"))
	if !ok {
		a.notFound(w)
		return
	}
	err := a.Evening.Act(r.Context(), id, action, a.Now())
	switch {
	case errors.Is(err, eveningset.ErrNoItem):
		a.notFound(w)
	case err != nil:
		a.fail(w, r, evidence.PWASaveFailed, "save that", err)
	case r.Header.Get(ActionHeader) != "":
		w.WriteHeader(http.StatusNoContent)
	default:
		next := "/evening"
		if action == eveningset.Done {
			// It is Done whether or not the question can be asked.
			if item, err := a.Evening.Item(r.Context(), id); err == nil && item.AsksTakeaway() && item.Takeaway == "" {
				next = takeawayPath(id)
			}
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
	}
}
