package happenings

import (
	"cmp"
	"slices"
	"time"
)

// Weekend is what the Digest's weekend block names (CONTEXT.md: Digest).
type Weekend struct {
	Friday, Sunday time.Time
	// Happenings are at most MaxWeekend, each once: what is on from Friday to
	// Sunday by day, then the runs ending by that Sunday, the one ending
	// soonest first. More is how many are left out.
	Happenings []Listed
	More       int
}

// MaxWeekend is the most Happenings a weekend block names.
const MaxWeekend = 10

// WeekendAfter picks from the stored Happenings those of the first weekend to
// start on day or after it: from a Saturday or Sunday it is the next one.
// day is a civil day, as Day gives it. One whose date is unclear is never
// picked. A run opening that weekend is on its opening day, as in ComingUp.
func WeekendAfter(stored []Listed, day time.Time) Weekend {
	friday := day.AddDate(0, 0, int(time.Friday-day.Weekday()+7)%7)
	w := Weekend{Friday: friday, Sunday: friday.AddDate(0, 0, 2)}
	type onDay struct {
		day time.Time
		Listed
	}
	var dated []onDay
	var ending []Listed
	for _, h := range stored {
		if h.When.Unclear() || h.Over(day) {
			continue
		}
		if next, ok := h.When.Next(friday); ok && !next.After(w.Sunday) {
			dated = append(dated, onDay{next, h})
		} else if h.When.Run() && !h.When.End.After(w.Sunday) {
			ending = append(ending, h)
		}
	}
	slices.SortStableFunc(dated, func(a, b onDay) int {
		return cmp.Or(a.day.Compare(b.day), byTime(a.Listed, b.Listed))
	})
	slices.SortStableFunc(ending, byEnd)
	for _, d := range dated {
		w.Happenings = append(w.Happenings, d.Listed)
	}
	w.Happenings = append(w.Happenings, ending...)
	if n := len(w.Happenings); n > MaxWeekend {
		w.Happenings, w.More = w.Happenings[:MaxWeekend], n-MaxWeekend
	}
	return w
}
