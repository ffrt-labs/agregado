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
func TestTheEveningIsBerlinsDateUntilFourInTheMorning(t *testing.T) {
	for _, c := range []struct{ name, now, want string }{
		{"in the evening", "2026-12-29T20:00:00Z", "2026-12-29"},
		{"past midnight in Berlin", "2026-12-29T23:30:00Z", "2026-12-29"},
		{"past midnight in UTC too", "2026-12-30T00:30:00Z", "2026-12-29"},
		{"a minute before the rollover", "2026-12-30T02:59:00Z", "2026-12-29"},
		{"at the rollover", "2026-12-30T03:00:00Z", "2026-12-30"},
		{"over New Year", "2027-01-01T01:00:00Z", "2026-12-31"},
		{"in summer", "2026-07-02T01:59:00Z", "2026-07-01"},
		{"in summer, at the rollover", "2026-07-02T02:00:00Z", "2026-07-02"},

		// Clocks go from 02:00 to 03:00: the night is an hour shorter.
		{"in spring, before the change", "2027-03-28T00:59:00Z", "2027-03-27"},
		{"in spring, after the change", "2027-03-28T01:59:00Z", "2027-03-27"},
		{"in spring, at the rollover", "2027-03-28T02:00:00Z", "2027-03-28"},
		// Clocks go from 03:00 back to 02:00: 02:30 comes twice.
		{"in autumn, the first 02:30", "2026-10-25T00:30:00Z", "2026-10-24"},
		{"in autumn, the second 02:30", "2026-10-25T01:30:00Z", "2026-10-24"},
		{"in autumn, a minute before the rollover", "2026-10-25T02:59:00Z", "2026-10-24"},
		{"in autumn, at the rollover", "2026-10-25T03:00:00Z", "2026-10-25"},
	} {
		if got := Evening(at(t, c.now)).Format(time.DateOnly); got != c.want {
			t.Errorf("%s: Evening(%s) = %s, want %s", c.name, c.now, got, c.want)
		}
	}
}

func TestASetOpensAtFiveInBerlinOrEarlierIfAskedTo(t *testing.T) {
	day := func(s string) time.Time { return at(t, s+"T00:00:00Z") }
	for _, c := range []struct {
		evening string
		asked   TimeOfDay
		want    string
	}{
		{"2026-12-29", TimeOfDay{17, 0}, "2026-12-29T16:00:00Z"},
		{"2026-07-01", TimeOfDay{17, 0}, "2026-07-01T15:00:00Z"},
		{"2027-03-28", TimeOfDay{17, 0}, "2027-03-28T15:00:00Z"}, // the day of the change
		{"2026-12-29", TimeOfDay{16, 30}, "2026-12-29T15:30:00Z"},
		{"2026-12-29", TimeOfDay{21, 0}, "2026-12-29T16:00:00Z"},
		// Before the rollover is late in the evening, not early.
		{"2026-12-29", TimeOfDay{0, 30}, "2026-12-29T16:00:00Z"},
		{"2026-12-29", TimeOfDay{4, 0}, "2026-12-29T03:00:00Z"},
	} {
		if got := opensAt(day(c.evening), c.asked); !got.Equal(at(t, c.want)) {
			t.Errorf("opensAt(%s, %v) = %s, want %s", c.evening, c.asked, got.UTC().Format(time.RFC3339), c.want)
		}
	}
}
