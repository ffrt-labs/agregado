package pwa

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/goals"
)

// Goals keeps the reader's Goals, at most goals.MaxActive of them active.
type Goals interface {
	Goals(ctx context.Context) (goals.List, error)
	// Add stores a new Goal, Parked when no place is free.
	Add(ctx context.Context, text goals.Text, active bool) (goals.Goal, error)
	// Activate makes a Goal active and Parks park, if not 0, in one step;
	// goals.ErrFull when that leaves no place.
	Activate(ctx context.Context, id, park int64) error
	Park(ctx context.Context, id int64) error
	Reword(ctx context.Context, id int64, text goals.Text) error
	Remove(ctx context.Context, id int64) error
}

// goalRow is one Goal on the Goals tab. InTheWay are the active Goals to
// choose from when making this one active needs one of them Parked.
type goalRow struct {
	goals.Goal
	InTheWay goals.List
}

// MaxTitle and MaxWhy are the forms' limits.
func (goalRow) MaxTitle() int   { return goals.MaxTitle }
func (goalRow) MaxWhy() int     { return goals.MaxWhy }
func (goalsView) MaxTitle() int { return goals.MaxTitle }
func (goalsView) MaxWhy() int   { return goals.MaxWhy }

type goalsView struct {
	Active, Parked []goalRow
}

// goalsView is the Goals tab. ?swap=<id> asks which active Goal to Park for
// that one, if no place is free.
func (a *App) goalsView(r *http.Request) (goalsView, error) {
	var view goalsView
	list, err := a.Goals.Goals(r.Context())
	if err != nil {
		return view, err
	}
	active := list.Active()
	swap, _ := strconv.ParseInt(r.URL.Query().Get("swap"), 10, 64)
	for _, g := range list {
		row := goalRow{Goal: g}
		if g.Active {
			view.Active = append(view.Active, row)
			continue
		}
		if g.ID == swap && len(active) >= goals.MaxActive {
			row.InTheWay = active
		}
		view.Parked = append(view.Parked, row)
	}
	return view, nil
}

// goalText reads a form's Goal, answering 400 itself when it is not one.
func goalText(w http.ResponseWriter, r *http.Request) (goals.Text, bool) {
	text, err := goals.NewText(r.PostFormValue("title"), r.PostFormValue("why"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return text, false
	}
	return text, true
}

// goalID reads the Goal's id from the path, answering 404 itself.
func (a *App) goalID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		a.notFound(w)
		return 0, false
	}
	return id, true
}

// askWhichToPark sends the reader to the question at the Goal's own row.
func askWhichToPark(w http.ResponseWriter, r *http.Request, id int64) {
	http.Redirect(w, r, fmt.Sprintf("/settings?tab=goals&swap=%d#goal-%d", id, id), http.StatusSeeOther)
}

// goalSaved answers a change to a Goal: back to the tab, or what went wrong.
func (a *App) goalSaved(w http.ResponseWriter, r *http.Request, done string, err error) {
	if errors.Is(err, goals.ErrNotFound) {
		a.notFound(w)
		return
	}
	if err != nil {
		evidence.Helper()
		a.fail(w, r, evidence.PWASaveFailed, "save the Goal", err)
		return
	}
	http.Redirect(w, r, "/settings?tab=goals&done="+done, http.StatusSeeOther)
}

// addGoal stores what was written first, so a fourth Goal is kept Parked
// while the reader chooses.
func (a *App) addGoal(w http.ResponseWriter, r *http.Request) {
	text, ok := goalText(w, r)
	if !ok {
		return
	}
	active := r.PostFormValue("active") == "1"
	g, err := a.Goals.Add(r.Context(), text, active)
	if err == nil && active && !g.Active {
		askWhichToPark(w, r, g.ID)
		return
	}
	done := "goal"
	if !active {
		done = "goal-later"
	}
	a.goalSaved(w, r, done, err)
}

func (a *App) rewordGoal(w http.ResponseWriter, r *http.Request) {
	id, ok := a.goalID(w, r)
	if !ok {
		return
	}
	text, ok := goalText(w, r)
	if !ok {
		return
	}
	a.goalSaved(w, r, "goal", a.Goals.Reword(r.Context(), id, text))
}

// activateGoal makes the Goal active, Parking the one the form names. With
// no place free and none named, it asks which.
func (a *App) activateGoal(w http.ResponseWriter, r *http.Request) {
	id, ok := a.goalID(w, r)
	if !ok {
		return
	}
	var park int64
	if s := r.PostFormValue("park"); s != "" {
		var err error
		if park, err = strconv.ParseInt(s, 10, 64); err != nil {
			http.Error(w, "choose a Goal to Park", http.StatusBadRequest)
			return
		}
	}
	err := a.Goals.Activate(r.Context(), id, park)
	if errors.Is(err, goals.ErrFull) {
		askWhichToPark(w, r, id)
		return
	}
	a.goalSaved(w, r, "goal", err)
}

func (a *App) parkGoal(w http.ResponseWriter, r *http.Request) {
	if id, ok := a.goalID(w, r); ok {
		a.goalSaved(w, r, "goal-parked", a.Goals.Park(r.Context(), id))
	}
}

// removeGoal takes a Goal already gone as removed: a second tap is no error.
func (a *App) removeGoal(w http.ResponseWriter, r *http.Request) {
	id, ok := a.goalID(w, r)
	if !ok {
		return
	}
	err := a.Goals.Remove(r.Context(), id)
	if errors.Is(err, goals.ErrNotFound) {
		err = nil
	}
	a.goalSaved(w, r, "goal-removed", err)
}
