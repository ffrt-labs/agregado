package happenings

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// 2026-12-18 is a Friday.

func TestTheWeekendIsTheNextFridayToSunday(t *testing.T) {
	for day, friday := range map[string]string{
		"2026-12-14": "2026-12-18", // Monday
		"2026-12-17": "2026-12-18", // Thursday
		"2026-12-18": "2026-12-18", // Friday: today
		"2026-12-19": "2026-12-25", // Saturday: the weekend still coming, not the one half over
		"2026-12-20": "2026-12-25", // Sunday
		"2026-12-28": "2027-01-01", // over the year
	} {
		w := WeekendAfter(nil, date(day))
		if !w.Friday.Equal(date(friday)) || !w.Sunday.Equal(date(friday).AddDate(0, 0, 2)) {
			t.Errorf("from %s: %s to %s, want from %s", day, w.Friday.Format(time.DateOnly), w.Sunday.Format(time.DateOnly), friday)
		}
	}
}

func weekendTitles(w Weekend) []string {
	var out []string
	for _, h := range w.Happenings {
		out = append(out, h.Title)
	}
	return out
}

func TestTheWeekendTakesWhatIsOnThenTheRunsEndingByItsSunday(t *testing.T) {
	for name, tc := range map[string]struct {
		day    string
		stored []Listed
		want   []string
	}{
		"by day, those with no time first, then by time": {"2026-12-18",
			[]Listed{datedOn("Sun", "", "2026-12-20"), datedOn("Fri late", "20:00", "2026-12-18"), datedOn("Fri early", "11:00", "2026-12-18"), datedOn("Fri any time", "", "2026-12-18"), datedOn("Sat", "10:00", "2026-12-19")},
			[]string{"Fri any time", "Fri early", "Fri late", "Sat", "Sun"}},
		"only Friday to Sunday": {"2026-12-16",
			[]Listed{datedOn("Wed", "", "2026-12-16"), datedOn("Thu", "", "2026-12-17"), datedOn("Fri", "", "2026-12-18"), datedOn("Sun", "", "2026-12-20"), datedOn("Mon", "", "2026-12-21")},
			[]string{"Fri", "Sun"}},
		"one on several days once, by its first day of the weekend": {"2026-12-18",
			[]Listed{datedOn("Sat and Sun", "", "2026-12-19", "2026-12-20"), datedOn("Thu and Fri", "", "2026-12-17", "2026-12-18"), datedOn("Wed and Mon", "", "2026-12-16", "2026-12-21")},
			[]string{"Thu and Fri", "Sat and Sun"}},
		"then runs ending by Sunday, the first to end first": {"2026-12-18",
			[]Listed{runFrom("Ends Sun", "2026-12-01", "2026-12-20"), runFrom("Ends Sat", "2026-12-01", "2026-12-19"), runFrom("Ends Mon", "2026-12-01", "2026-12-21"), runFrom("Ended Thu", "2026-12-01", "2026-12-17"), datedOn("Sun", "20:00", "2026-12-20")},
			[]string{"Sun", "Ends Sat", "Ends Sun"}},
		"a run ending before the weekend is still a last chance on an earlier day": {"2026-12-14",
			[]Listed{runFrom("Ends Wed", "2026-12-01", "2026-12-16"), runFrom("Ended Sun", "2026-12-01", "2026-12-13"), runFrom("Tue to Sat", "2026-12-15", "2026-12-19")},
			[]string{"Ends Wed", "Tue to Sat"}},
		"a run opening that weekend is on its opening day": {"2026-12-18",
			[]Listed{runFrom("Opens Mon", "2026-12-21", "2027-01-10"), runFrom("Opens Sat", "2026-12-19", "2027-01-10"), datedOn("Sun", "", "2026-12-20")},
			[]string{"Opens Sat", "Sun"}},
		"so is one opening on its Friday": {"2026-12-16",
			[]Listed{runFrom("Opens Fri", "2026-12-18", "2027-01-10"), runFrom("Opened Thu", "2026-12-17", "2027-01-10")},
			[]string{"Opens Fri"}},
		"and on the Friday itself": {"2026-12-18",
			[]Listed{runFrom("Opens today", "2026-12-18", "2027-01-10")},
			[]string{"Opens today"}},
		"a run whose issue does not say when it opened is not opening": {"2026-12-16",
			[]Listed{noStart(runFrom("Until Jan", "2026-12-18", "2027-01-10")), noStart(runFrom("Until Sun", "2026-12-14", "2026-12-20"))},
			[]string{"Until Sun"}},
		"a run with no end given is never ending, but may open": {"2026-12-18",
			[]Listed{noEnd(runFrom("Since November", "2026-11-05", "2026-12-20")), noEnd(runFrom("From Sat", "2026-12-19", "2026-12-25"))},
			[]string{"From Sat"}},
		"never one whose date is unclear": {"2026-12-18",
			[]Listed{unclearUntil("Unclear", "2026-12-20")}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := weekendTitles(WeekendAfter(tc.stored, date(tc.day))); !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTheWeekendNamesTenHappeningsAndCountsTheRest(t *testing.T) {
	var stored []Listed
	for i := range 10 {
		stored = append(stored, datedOn(fmt.Sprintf("Sat %02d", i), "", "2026-12-19"))
	}
	if w := WeekendAfter(stored, date("2026-12-18")); len(w.Happenings) != 10 || w.More != 0 {
		t.Fatalf("ten: %d named, %d more", len(w.Happenings), w.More)
	}
	stored = append([]Listed{runFrom("Ends Sun", "2026-12-01", "2026-12-20")}, append(stored, datedOn("Fri", "", "2026-12-18"))...)
	w := WeekendAfter(stored, date("2026-12-18"))
	if len(w.Happenings) != 10 || w.More != 2 || w.Happenings[0].Title != "Fri" || w.Happenings[9].Title != "Sat 08" {
		t.Fatalf("twelve: %q, %d more", weekendTitles(w), w.More)
	}
}
