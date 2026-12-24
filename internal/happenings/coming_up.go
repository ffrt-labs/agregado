package happenings

import (
	"cmp"
	"slices"
	"time"
)

// Listed is a stored Happening and every Listings Source that announced it,
// each named once. Its Announced is its newest announcement.
type Listed struct {
	Happening
	Sources []string
}

// Over reports whether the Happening is behind day, a day as Day gives it.
// Happenings have no end time, so each lasts to the end of its last day; a run
// with no stated end, to the last day it is listed; one date unclear, to the
// end of its issue's period.
func (h Happening) Over(day time.Time) bool {
	if h.When.Unclear() {
		return h.Announced.Period.End.Before(day)
	}
	return h.When.End.Before(day)
}

// Next is the first day from day on that a dated Happening is on, or that a
// run opens. ok is false for a run already going, a Happening that is over
// and one whose date is unclear.
func (w When) Next(day time.Time) (next time.Time, ok bool) {
	days := w.Days
	if w.Run() {
		// A run counts as open from its opening day on.
		if !w.Start.After(day) {
			return time.Time{}, false
		}
		days = []time.Time{w.Start}
	}
	for _, d := range days {
		if !d.Before(day) {
			return d, true
		}
	}
	return time.Time{}, false
}

// Upcoming is what Coming Up shows (CONTEXT.md: Coming Up), each Happening
// once.
type Upcoming struct {
	// Days hold the dated Happenings by the next day they are on, and the
	// runs not open yet by their opening day.
	Days []UpcomingDay
	// Running are the runs open now, the one ending soonest first, those with
	// no stated end last.
	Running []Listed
	// Unclear are those whose date is unclear, the one whose issue's period
	// ends soonest first.
	Unclear []Listed
}

// UpcomingDay is one day's Happenings: those with no time first, then by time.
type UpcomingDay struct {
	Day        time.Time
	Happenings []Listed
}

// ComingUp groups the stored Happenings that are not over at now. It is
// Berlin's day that counts, so nothing has to run for one to go.
func ComingUp(stored []Listed, now time.Time) Upcoming {
	today := Day(now)
	var up Upcoming
	byDay := map[time.Time][]Listed{}
	for _, h := range stored {
		if h.Over(today) {
			continue
		}
		if next, ok := h.When.Next(today); ok {
			byDay[next] = append(byDay[next], h)
		} else if h.When.Unclear() {
			up.Unclear = append(up.Unclear, h)
		} else {
			up.Running = append(up.Running, h)
		}
	}
	for day, list := range byDay {
		slices.SortStableFunc(list, byTime)
		up.Days = append(up.Days, UpcomingDay{Day: day, Happenings: list})
	}
	slices.SortFunc(up.Days, func(a, b UpcomingDay) int { return a.Day.Compare(b.Day) })
	slices.SortStableFunc(up.Running, byEnd)
	slices.SortStableFunc(up.Unclear, func(a, b Listed) int {
		return cmp.Or(a.Announced.Period.End.Compare(b.Announced.Period.End), cmp.Compare(a.Title, b.Title))
	})
	return up
}

// byTime orders one day's Happenings: those with no time first.
func byTime(a, b Listed) int {
	return cmp.Or(cmp.Compare(a.Time, b.Time), cmp.Compare(a.Title, b.Title))
}

// byEnd orders runs, the one ending soonest first, those with no stated end
// last.
func byEnd(a, b Listed) int {
	switch {
	case a.When.NoEnd && b.When.NoEnd:
		return cmp.Compare(a.Title, b.Title)
	case a.When.NoEnd:
		return 1
	case b.When.NoEnd:
		return -1
	}
	return cmp.Or(a.When.End.Compare(b.When.End), cmp.Compare(a.Title, b.Title))
}
