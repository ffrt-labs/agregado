package happenings

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	_ "time/tzdata" // the service's image has no zone files
)

// Dates are civil: a time.Time at midnight UTC that stands for the day in
// Berlin, where the Happenings are.

var berlin = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err) // embedded above
	}
	return loc
}()

// Day is the day it is in Berlin at t.
func Day(t time.Time) time.Time {
	y, m, d := t.In(berlin).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Period is the days an issue covers, both included.
type Period struct{ Start, End time.Time }

func (p Period) holds(d time.Time) bool { return !d.Before(p.Start) && !d.After(p.End) }

const (
	// maxPeriodDays is the longest period an issue is believed to cover (a
	// monthly's), and maxPeriodLead how far ahead of its publication one may
	// start.
	maxPeriodDays = 31
	maxPeriodLead = 14
	// defaultPeriodDays holds each weekday once.
	defaultPeriodDays = 7
)

// IssuePeriod is the period from start to end (YYYY-MM-DD) the model read in
// an issue published at published. When that is absent or cannot be right,
// it is the week from publication, and stated is false.
func IssuePeriod(start, end string, published time.Time) (p Period, stated bool) {
	day := Day(published)
	p = Period{Start: day, End: day.AddDate(0, 0, defaultPeriodDays-1)}
	s, err := parseDay(start)
	if err != nil {
		return p, false
	}
	e, err := parseDay(end)
	if err != nil || e.Before(s) || e.Before(day) ||
		s.After(day.AddDate(0, 0, maxPeriodLead)) || !e.Before(s.AddDate(0, 0, maxPeriodDays)) {
		return p, false
	}
	return Period{Start: s, End: e}, true
}

// MaxDays is how many specific days a dated Happening falls on at most;
// one that goes on longer is a run (CONTEXT.md: Happening).
const MaxDays = 3

// openRunDays is how many days a run with no stated end stays listed from its
// opening at least.
const openRunDays = 7

// When is a Happening's checked dates, from its first day to its last.
// Days are a dated Happening's one to three days; a run has none. The zero
// When is date unclear.
type When struct {
	Start, End time.Time
	Days       []time.Time
	// NoStart: the issue does not say that it opens on Start, only that it is
	// on by then. NoEnd: it does not say that End is the last day. A run is
	// then listed until End for want of a better day, and a dated Happening is
	// on that day, and may be on later ones.
	NoStart, NoEnd bool
}

func (w When) Unclear() bool { return w.Start.IsZero() }
func (w When) Run() bool     { return !w.Unclear() && len(w.Days) == 0 }

// on is the When of these days, in order.
func on(days []time.Time) When {
	w := When{Start: days[0], End: days[len(days)-1]}
	if len(days) <= MaxDays {
		w.Days = days
	}
	return w
}

// Claim is what the model says an entry's dates are, all YYYY-MM-DD: either
// its specific days, or a range whose From or Until may be "" when the issue
// does not say. Quote is the words it read them from.
type Claim struct {
	Quote       string
	Dates       []string
	From, Until string
}

// Check turns a claim into dates that agree with the issue, or says why it
// cannot: the words must be in the issue, a named weekday must match its
// date, a date the words spell out must be the date claimed, and the
// Happening must not be over before the issue's period. Weekdays with no
// date beside them count only within that period.
func Check(c Claim, issue string, period Period) (When, error) {
	if !quoted(c.Quote, issue) {
		return When{}, errors.New("the quoted words are not in the issue")
	}
	days, from, until, err := c.parse()
	if err != nil {
		return When{}, err
	}
	words := readWords(c.Quote)

	var w When
	switch {
	case len(days) == 1 && until.IsZero() && words.opensFrom(days[0]):
		w, err = checkRange(days[0], until, words, period) // "ab 27.12." is no single day
	case len(days) > 0 && until.IsZero():
		w, err = checkDays(days, words, period)
	case len(days) > 0:
		if from.IsZero() {
			from = days[0]
		}
		w, err = checkRange(from, until, words, period)
	case from.IsZero() && until.IsZero():
		err = errors.New("no date given")
	default:
		w, err = checkRange(from, until, words, period)
	}
	if err != nil {
		return When{}, err
	}
	if w.End.Before(period.Start) {
		return When{}, fmt.Errorf("over on %s, before the issue's period", w.End.Format(time.DateOnly))
	}
	return w, nil
}

func (c Claim) parse() (days []time.Time, from, until time.Time, err error) {
	for _, s := range c.Dates {
		d, err := parseDay(s)
		if err != nil {
			return nil, from, until, err
		}
		days = append(days, d)
	}
	slices.SortFunc(days, time.Time.Compare)
	days = slices.Compact(days)
	if strings.TrimSpace(c.From) != "" {
		if from, err = parseDay(c.From); err != nil {
			return nil, from, until, err
		}
	}
	if strings.TrimSpace(c.Until) != "" {
		if until, err = parseDay(c.Until); err != nil {
			return nil, from, until, err
		}
	}
	return days, from, until, nil
}

// checkDays checks specific days.
func checkDays(days []time.Time, words words, period Period) (When, error) {
	for _, named := range words.dates {
		if !slices.ContainsFunc(days, named.is) {
			return When{}, fmt.Errorf("the words name %s, which is not among the dates", named)
		}
	}
	for _, d := range days {
		weekdays := words.all
		if i := slices.IndexFunc(words.dates, func(n namedDate) bool { return n.is(d) }); i >= 0 {
			// The weekday beside a date is that date's; one standing alone
			// may be any date's.
			if weekdays = words.dates[i].weekdays; weekdays == 0 {
				weekdays = words.loose()
			}
		}
		if weekdays != 0 && !weekdays.has(d.Weekday()) {
			return When{}, contradiction(d)
		}
	}
	if words.onlyWeekdays() {
		days = slices.DeleteFunc(days, func(d time.Time) bool { return !period.holds(d) })
		if len(days) == 0 {
			return When{}, errors.New("a weekday with no date, outside the issue's period")
		}
	}
	w := on(days)
	// Four weekdays or more are opening days, which say neither when it opened
	// nor when it ends; four dates say both. A single day is never the end.
	w.NoStart = w.Run() && words.onlyWeekdays()
	w.NoEnd = !w.Run() || words.onlyWeekdays()
	return w, nil
}

// checkRange checks a range, either end of which may be zero.
func checkRange(from, until time.Time, words words, period Period) (When, error) {
	w := When{NoStart: from.IsZero() || !words.opensOn(from), NoEnd: until.IsZero()}
	if from.IsZero() {
		from = period.Start // already going
	}
	if w.NoEnd {
		until = later(from, period.End)
	}
	if until.Before(from) {
		return When{}, fmt.Errorf("ends on %s, before it starts or before the issue's period", until.Format(time.DateOnly))
	}
	for _, named := range words.dates {
		d, ok := named.within(from, until)
		if !ok {
			return When{}, fmt.Errorf("the words name %s, which is not in the range", named)
		}
		if named.weekdays != 0 && !named.weekdays.has(d.Weekday()) {
			return When{}, contradiction(d)
		}
	}
	if !w.NoEnd {
		if words.last != 0 && !words.last.has(until.Weekday()) {
			return When{}, contradiction(until)
		}
		if len(words.dates) > 0 && words.last == 0 && !slices.ContainsFunc(words.dates, func(n namedDate) bool { return n.is(until) }) {
			return When{}, fmt.Errorf("ends on %s, which the words do not name", until.Format(time.DateOnly))
		}
	}

	// "ab Sa" is an opening, as "ab 27.12." is, not a day it is on.
	opening := words.first.has(from.Weekday()) && words.last == 0 && period.holds(from)
	weekdaysOnly := words.onlyWeekdays() && !(w.NoEnd && opening)
	if weekdaysOnly {
		w.NoEnd = words.last == 0
		from = later(from, period.Start)
		if until.After(period.End) {
			until = period.End
		}
		if until.Before(from) {
			return When{}, errors.New("a weekday with no date, outside the issue's period")
		}
	} else if w.NoEnd {
		w.Start, w.End = from, later(period.End, from.AddDate(0, 0, openRunDays-1))
		return w, nil
	}

	var days []time.Time
	for d := from; !d.After(until); d = d.AddDate(0, 0, 1) {
		if words.opening == 0 || words.opening.has(d.Weekday()) {
			days = append(days, d)
		}
	}
	if len(days) == 0 {
		return When{}, errors.New("no named weekday falls in the range")
	}
	w.Start, w.End = from, until
	if known := on(days); !known.Run() || weekdaysOnly {
		w.Start, w.End, w.Days = known.Start, known.End, known.Days
	}
	return w, nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func contradiction(d time.Time) error {
	return fmt.Errorf("%s is a %s, not the weekday named", d.Format(time.DateOnly), d.Weekday())
}

func parseDay(s string) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date", s)
	}
	return d, nil
}

// Clock is a start time as "15:04", or "" for anything else.
func Clock(s string) string {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return t.Format("15:04")
}
