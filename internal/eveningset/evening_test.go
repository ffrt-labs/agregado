package eveningset

import (
	"testing"
	"time"
)

func at(t *testing.T, s string) time.Time {
	t.Helper()
	instant, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return instant
}

// Instants are in UTC; Berlin is one hour ahead in winter, two in summer.
func TestTheEveningIsBerlinsDateUntilAfterTheNextDigest(t *testing.T) {
	for _, c := range []struct{ name, now, want string }{
		{"in the evening", "2026-12-29T20:00:00Z", "2026-12-29"},
		{"past midnight in Berlin", "2026-12-29T23:30:00Z", "2026-12-29"},
		{"a minute before the rollover", "2026-12-30T07:14:00Z", "2026-12-29"},
		{"at the rollover", "2026-12-30T07:15:00Z", "2026-12-30"},
		{"over New Year", "2027-01-01T01:00:00Z", "2026-12-31"},
		{"in summer", "2026-07-02T06:14:00Z", "2026-07-01"},
		{"in summer, at the rollover", "2026-07-02T06:15:00Z", "2026-07-02"},
		{"in spring, the day the clocks change", "2027-03-28T06:14:00Z", "2027-03-27"},
		{"in spring, at the rollover", "2027-03-28T06:15:00Z", "2027-03-28"},
		{"in autumn, the day the clocks change", "2026-10-25T07:14:00Z", "2026-10-24"},
		{"in autumn, at the rollover", "2026-10-25T07:15:00Z", "2026-10-25"},
	} {
		if got := Evening(at(t, c.now)).Format(time.DateOnly); got != c.want {
			t.Errorf("%s: Evening(%s) = %s, want %s", c.name, c.now, got, c.want)
		}
	}
}
