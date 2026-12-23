package happenings

import (
	"slices"
	"testing"
	"time"
)

func datedOn(title, clock string, days ...string) Listed {
	var ds []time.Time
	for _, d := range days {
		ds = append(ds, date(d))
	}
	return Listed{Happening: Happening{Title: title, Time: clock, When: on(ds)}}
}

func runFrom(title, from, until string) Listed {
	return Listed{Happening: Happening{Title: title, When: When{Start: date(from), End: date(until)}}}
}

func noStart(h Listed) Listed { h.When.NoStart = true; return h }
func noEnd(h Listed) Listed   { h.When.NoEnd = true; return h }

func unclearUntil(title, end string) Listed {
	return Listed{Happening: Happening{Title: title, Announced: Announcement{Period: Period{Start: date("2026-12-18"), End: date(end)}}}}
}

// layout is the page as lines: a day, "running" or "unclear", then titles.
func layout(u Upcoming) []string {
	var out []string
	add := func(name string, list []Listed) {
		if len(list) == 0 {
			return
		}
		out = append(out, name)
		for _, h := range list {
			out = append(out, h.Title)
		}
	}
	for _, d := range u.Days {
		add(d.Day.Format(time.DateOnly), d.Happenings)
	}
	add("running", u.Running)
	add("unclear", u.Unclear)
	return out
}

func TestComingUpGroupsWhatIsAhead(t *testing.T) {
	noon := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		now    time.Time
		stored []Listed
		want   []string
	}{
		"dated by day, those with no time first, then by time": {noon,
			[]Listed{datedOn("Late", "20:00", "2026-12-20"), datedOn("Tonight", "19:00", "2026-12-19"), datedOn("Early", "11:00", "2026-12-20"), datedOn("Any time", "", "2026-12-20")},
			[]string{"2026-12-19", "Tonight", "2026-12-20", "Any time", "Early", "Late"}},
		"several days appear once, under the next one": {noon,
			[]Listed{datedOn("Fri and Sun", "10:00", "2026-12-18", "2026-12-20"), datedOn("Fri to Sun", "10:00", "2026-12-18", "2026-12-19", "2026-12-20"), datedOn("Mon and Tue", "", "2026-12-21", "2026-12-22")},
			[]string{"2026-12-19", "Fri to Sun", "2026-12-20", "Fri and Sun", "2026-12-21", "Mon and Tue"}},
		"runs still going once each, the one ending soonest first": {noon,
			[]Listed{runFrom("Long", "2026-11-01", "2027-02-01"), runFrom("Short", "2026-12-10", "2026-12-23"), runFrom("Opens today", "2026-12-19", "2027-01-03")},
			[]string{"running", "Short", "Opens today", "Long"}},
		"runs with no end given are last, and go when their last listed day is over": {noon,
			[]Listed{noEnd(runFrom("Open B", "2026-11-05", "2026-12-20")), noEnd(runFrom("Open A", "2026-11-05", "2026-12-27")), noEnd(runFrom("Lapsed", "2026-11-05", "2026-12-18")), runFrom("Long", "2026-11-01", "2027-02-01")},
			[]string{"running", "Long", "Open A", "Open B"}},
		"a run not open yet is under its opening day": {noon,
			[]Listed{runFrom("Ice rink", "2026-12-21", "2027-01-10"), datedOn("Concert", "20:00", "2026-12-21")},
			[]string{"2026-12-21", "Ice rink", "Concert"}},
		"date unclear until its issue's period is over": {noon,
			[]Listed{unclearUntil("Next week", "2026-12-26"), unclearUntil("Today", "2026-12-19"), unclearUntil("Past", "2026-12-18")},
			[]string{"unclear", "Today", "Next week"}},
		"what is over is gone, whatever its kind": {noon,
			[]Listed{datedOn("Yesterday", "23:00", "2026-12-17", "2026-12-18"), runFrom("Ended", "2026-11-01", "2026-12-18"), runFrom("Last day", "2026-11-01", "2026-12-19")},
			[]string{"running", "Last day"}},
		// No Happening has an end time, so it lasts to the end of its day.
		"a start time already past keeps it until midnight": {time.Date(2026, 12, 19, 22, 59, 0, 0, time.UTC),
			[]Listed{datedOn("Matinee", "11:00", "2026-12-19")},
			[]string{"2026-12-19", "Matinee"}},
		"midnight is Berlin's": {time.Date(2026, 12, 19, 23, 0, 0, 0, time.UTC),
			[]Listed{datedOn("Matinee", "11:00", "2026-12-19"), datedOn("Sunday", "", "2026-12-20")},
			[]string{"2026-12-20", "Sunday"}},
		"summer midnight is Berlin's": {time.Date(2026, 7, 4, 22, 0, 0, 0, time.UTC),
			[]Listed{datedOn("Saturday", "", "2026-07-04"), datedOn("Sunday", "", "2026-07-05")},
			[]string{"2026-07-05", "Sunday"}},
		"nothing": {noon, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := layout(ComingUp(tc.stored, tc.now)); !slices.Equal(got, tc.want) {
				t.Errorf("got  %v\nwant %v", got, tc.want)
			}
		})
	}
}
