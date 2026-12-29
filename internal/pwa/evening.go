package pwa

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/evidence"
)

// ActionHeader marks an action app.js or sw.js sends for the reader, who has
// moved on to the next item: it is answered without a page.
const ActionHeader = "X-Agregado-Action"

// Evening is the Evening Set (internal/eveningset).
type Evening interface {
	Tonight(ctx context.Context, now time.Time) (eveningset.Tonight, error)
	Copies(ctx context.Context, set eveningset.Set) (map[int]eveningset.Copy, error)
	Shown(ctx context.Context, set eveningset.Set, now time.Time) error
	Act(ctx context.Context, evening time.Time, position int, action eveningset.Action, now time.Time) error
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
	// Of is how many items the set has.
	Of int
	// Shown is the one item the page starts with.
	Shown bool
	// Action is where its forms post, without the action's name.
	Action string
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
	a.render(w, status, "evening.html", newEveningView(tonight, copies, down))
}

func newEveningView(tonight eveningset.Tonight, copies map[int]eveningset.Copy, down bool) eveningView {
	key := tonight.Evening.Format(time.DateOnly)
	view := eveningView{Status: tonight.Status, Down: down, Date: tonight.Evening.Format("Monday, January 2"), Key: key, Opens: tonight.Opens.Format("15:04")}
	for i, item := range tonight.Set.Waiting() {
		view.Items = append(view.Items, eveningItem{
			Item: item, Copy: copies[item.Position], Of: len(tonight.Set.Items), Shown: i == 0,
			Action: "/evening/" + key + "/" + strconv.Itoa(item.Position) + "/",
		})
	}
	return view
}

// actOnEvening records Done, Skip or that the original was opened. The path
// names the evening, so an action made offline and sent the next day counts
// for its own; each is safe to send twice.
func (a *App) actOnEvening(w http.ResponseWriter, r *http.Request) {
	evening, dateErr := time.Parse(time.DateOnly, chi.URLParam(r, "date"))
	position, positionErr := strconv.Atoi(chi.URLParam(r, "position"))
	action, ok := eveningset.ParseAction(chi.URLParam(r, "action"))
	if a.Evening == nil || dateErr != nil || positionErr != nil || !ok {
		a.notFound(w)
		return
	}
	err := a.Evening.Act(r.Context(), evening, position, action, a.Now())
	switch {
	case errors.Is(err, eveningset.ErrNoItem):
		a.notFound(w)
	case err != nil:
		a.fail(w, r, evidence.PWASaveFailed, "save that", err)
	case r.Header.Get(ActionHeader) != "":
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Redirect(w, r, "/evening", http.StatusSeeOther)
	}
}
