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

// Rollover is when one evening ends and the next begins: just after the Digest
// of 08:00, which decides what is left over for Discoveries. A set is there to
// read from then until the next one replaces it.
var Rollover = TimeOfDay{8, 15}

var berlin = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err) // embedded above
	}
	return loc
}()

// Evening is the evening it is at t, which lasts a day: Berlin's date, or the
// day before until the Rollover. It is a civil date, at midnight UTC. It reads
// the clock and never subtracts hours, which would be wrong on the nights the
// clocks change.
func Evening(t time.Time) time.Time {
	local := t.In(berlin)
	y, m, d := local.Date()
	if (TimeOfDay{local.Hour(), local.Minute()}).before(Rollover) {
		d--
	}
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
