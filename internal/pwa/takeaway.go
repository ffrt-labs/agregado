package pwa

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/evidence"
)

// takeawayView asks what the reader will use from a Bookmark just finished.
type takeawayView struct {
	eveningset.Item
	// Hidden: it is on the Evening Set's page, where app.js shows it after
	// Done. On its own page it is all there is.
	Hidden bool
	// Action is where the answer posts.
	Action string
}

// MaxLength is the form's limit.
func (takeawayView) MaxLength() int { return eveningset.MaxTakeaway }

// itemOf reads the evening and the position from the path, answering 404
// itself.
func (a *App) itemOf(w http.ResponseWriter, r *http.Request) (eveningset.ItemID, bool) {
	evening, dateErr := time.Parse(time.DateOnly, chi.URLParam(r, "date"))
	position, positionErr := strconv.Atoi(chi.URLParam(r, "position"))
	if a.Evening == nil || dateErr != nil || positionErr != nil {
		a.notFound(w)
		return eveningset.ItemID{}, false
	}
	return eveningset.ItemID{Evening: evening, Position: position}, true
}

// itemPath is what an item's own paths start with.
func itemPath(id eveningset.ItemID) string {
	return "/evening/" + id.Evening.Format(time.DateOnly) + "/" + strconv.Itoa(id.Position) + "/"
}

func takeawayPath(id eveningset.ItemID) string { return itemPath(id) + "takeaway" }

// askTakeaway is the question on a page of its own, for a reader without
// script.
func (a *App) askTakeaway(w http.ResponseWriter, r *http.Request) {
	id, ok := a.itemOf(w, r)
	if !ok {
		return
	}
	item, err := a.Evening.Item(r.Context(), id)
	switch {
	case errors.Is(err, eveningset.ErrNoItem) || err == nil && !item.AsksTakeaway():
		a.notFound(w)
	case err != nil:
		a.fail(w, r, evidence.PWALoadFailed, "load the item", err)
	default:
		a.render(w, http.StatusOK, "takeaway.html", takeawayView{Item: item, Action: takeawayPath(id)})
	}
}

// keepTakeaway stores the reader's line. The outbox drops an answer of 4xx and
// tries again after a 5xx, so only text that can never be kept gets a 4xx.
func (a *App) keepTakeaway(w http.ResponseWriter, r *http.Request) {
	id, ok := a.itemOf(w, r)
	if !ok {
		return
	}
	err := a.Evening.Takeaway(r.Context(), id, r.PostFormValue("text"), a.Now())
	switch {
	case errors.Is(err, eveningset.ErrTakeaway):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, eveningset.ErrNoItem):
		a.notFound(w)
	case err != nil:
		a.fail(w, r, evidence.PWASaveFailed, "save the Takeaway", err)
	case r.Header.Get(ActionHeader) != "":
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Redirect(w, r, "/evening", http.StatusSeeOther)
	}
}
