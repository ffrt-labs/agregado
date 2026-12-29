package pwa

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/happenings"
)

// Happenings reads every stored Happening; which of them are still ahead is
// happenings.ComingUp's to say.
type Happenings interface {
	Stored(ctx context.Context) ([]happenings.Listed, error)
}

type comingUpView struct {
	Today  string
	Groups []happeningGroup
}

// happeningGroup is one heading of Coming Up and what is under it.
type happeningGroup struct {
	Label, Dek string
	Happenings []happeningRow
}

type happeningRow struct {
	happenings.Listed
	// Dates is what the heading above does not say of when it is on, "" when
	// it says it all.
	Dates string
}

// comingUp is what is on from now, Berlin's day (CONTEXT.md: Coming Up).
// Happenings are not judged: no Score or Vote, and following one's link
// records no Open.
func (a *App) comingUp(w http.ResponseWriter, r *http.Request) {
	stored, err := a.Happenings.Stored(r.Context())
	if err != nil {
		a.fail(w, r, evidence.PWALoadFailed, "load Coming Up", err)
		return
	}
	now := a.Now()
	a.render(w, http.StatusOK, "coming_up.html", newComingUpView(happenings.ComingUp(stored, now), happenings.Day(now)))
}

func newComingUpView(up happenings.Upcoming, today time.Time) comingUpView {
	view := comingUpView{Today: longDay(today, today)}
	add := func(label, dek string, list []happenings.Listed, dates func(happenings.Listed) string) {
		if len(list) == 0 {
			return
		}
		group := happeningGroup{Label: label, Dek: dek}
		for _, h := range list {
			group.Happenings = append(group.Happenings, happeningRow{Listed: h, Dates: dates(h)})
		}
		view.Groups = append(view.Groups, group)
	}
	for _, d := range up.Days {
		add(longDay(d.Day, today), "", d.Happenings, func(h happenings.Listed) string { return dateRange(h.When, today) })
	}
	add("Still running", "Already open, the first to end first", up.Running,
		func(h happenings.Listed) string { return runEnd(h.When, today) })
	add("Date unclear", "As the newsletter put it", up.Unclear, func(h happenings.Listed) string {
		if h.Announced.DateText == "" {
			return ""
		}
		return "“" + h.Announced.DateText + "”"
	})
	return view
}

// runEnd is when a run ends, as far as its issue says.
func runEnd(run happenings.When, today time.Time) string {
	if run.NoEnd {
		return "No end date given"
	}
	return "Until " + shortDay(run.End, today)
}

// dateRange is a Happening's full dates when it is on more than one day:
// "Fri, Dec 18 to Sun, Dec 20", or each day when there are gaps. A run
// whose issue leaves out its opening or its end shows only that end.
func dateRange(when happenings.When, today time.Time) string {
	if when.Run() && (when.NoStart || when.NoEnd) {
		return runEnd(when, today)
	}
	if when.Start.Equal(when.End) {
		return ""
	}
	if n := len(when.Days); n > 0 && !when.Start.AddDate(0, 0, n-1).Equal(when.End) {
		days := make([]string, n)
		for i, d := range when.Days {
			days[i] = shortDay(d, today)
		}
		return strings.Join(days[:n-1], "; ") + " and " + days[n-1]
	}
	return shortDay(when.Start, today) + " to " + shortDay(when.End, today)
}

func longDay(d, today time.Time) string  { return d.Format("Monday, January 2" + yearUnless(d, today)) }
func shortDay(d, today time.Time) string { return d.Format("Mon, Jan 2" + yearUnless(d, today)) }

// yearUnless is the layout of d's year, left out when it is today's.
func yearUnless(d, today time.Time) string {
	if d.Year() == today.Year() {
		return ""
	}
	return ", 2006"
}
