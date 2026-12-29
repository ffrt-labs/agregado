package eveningset

import (
	"time"

	_ "time/tzdata" // the service's image has no zone files
)

// TimeOfDay is a time on Berlin's clocks.
type TimeOfDay struct{ Hour, Minute int }

func (t TimeOfDay) before(u TimeOfDay) bool {
	return t.Hour < u.Hour || t.Hour == u.Hour && t.Minute < u.Minute
}

var (
	// OpensAt is when a set may be built, unless Config.Opens says earlier:
	// built sooner, it would miss what is saved during the day.
	OpensAt = TimeOfDay{17, 0}
	// Rollover is when one evening ends and the next one's date begins, so
	// reading past midnight is still tonight.
	Rollover = TimeOfDay{4, 0}
)

var berlin = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err) // embedded above
	}
	return loc
}()

// Evening is the evening it is at t: Berlin's date, or the day before until
// the Rollover. It is a civil date, at midnight UTC. It reads the clock and
// never subtracts hours, which would be wrong on the nights the clocks change.
func Evening(t time.Time) time.Time {
	local := t.In(berlin)
	y, m, d := local.Date()
	if (TimeOfDay{local.Hour(), local.Minute()}).before(Rollover) {
		d--
	}
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// opensAt is the moment the evening's set may be built: at OpensAt, or at
// asked when that is earlier in the evening. A time before the Rollover is
// after midnight, so it is later.
func opensAt(evening time.Time, asked TimeOfDay) time.Time {
	at := OpensAt
	if asked.before(at) && !asked.before(Rollover) {
		at = asked
	}
	return time.Date(evening.Year(), evening.Month(), evening.Day(), at.Hour, at.Minute, 0, 0, berlin)
}
