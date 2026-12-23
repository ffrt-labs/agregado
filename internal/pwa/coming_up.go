package pwa

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/happenings"
)

// Happenings reads the stored Happenings by date (CONTEXT.md: Coming Up).
type Happenings interface {
	ComingUp(ctx context.Context) ([]happenings.Happening, error)
}

type happeningRow struct {
	happenings.Happening
	// Dates is when it is on, "" when that is unclear.
	Dates string
}

// comingUp lists the stored Happenings by date (#288). They are not judged:
// no Score or Vote, and following one's link records no Open.
func (a *App) comingUp(w http.ResponseWriter, r *http.Request) {
	list, err := a.Happenings.ComingUp(r.Context())
	if err != nil {
		a.fail(w, "load Coming Up", err)
		return
	}
	rows := make([]happeningRow, len(list))
	for i, h := range list {
		rows[i] = happeningRow{Happening: h, Dates: dateLine(h.When)}
	}
	a.render(w, http.StatusOK, "coming_up.html", rows)
}

func dateLine(when happenings.When) string {
	long := func(d time.Time) string { return d.Format("Monday, January 2, 2006") }
	if when.Unclear() {
		return ""
	}
	if when.Run() {
		return long(when.Start) + " to " + long(when.End)
	}
	days := make([]string, len(when.Days))
	for i, d := range when.Days {
		days[i] = long(d)
	}
	return strings.Join(days, " and ")
}
