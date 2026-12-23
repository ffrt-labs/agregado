package happenings

import (
	"strings"
	"testing"
	"time"
)

// weekend is the period of an invented what's-on issue covering
// 18.12. - 20.12.26, a Friday to a Sunday.
var weekend = Period{Start: date("2026-12-18"), End: date("2026-12-20")}

func date(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

// show is a When as text: its days, "start..end" for a run, with "?" when no
// end is stated, "" when unclear.
func show(w When) string {
	if w.Unclear() {
		return ""
	}
	if w.Run() {
		s := w.Start.Format(time.DateOnly) + ".." + w.End.Format(time.DateOnly)
		if w.NoEnd {
			s += "?"
		}
		return s
	}
	var days []string
	for _, d := range w.Days {
		days = append(days, d.Format(time.DateOnly))
	}
	return strings.Join(days, " ")
}

func TestCheckDates(t *testing.T) {
	d := func(days ...string) []string { return days }
	for _, tc := range []struct {
		name  string
		quote string
		dates []string
		from  string
		until string
		want  string // "" is date unclear
	}{
		{name: "a weekday in the issue's period", quote: "So 16 Uhr", dates: d("2026-12-20"), want: "2026-12-20"},
		{name: "weekdays with an end date are a run", quote: "Fr, Sa, So - bis 3.1.27", from: "2026-12-18", until: "2027-01-03", want: "2026-12-18..2027-01-03"},
		{name: "a run already going starts with the issue", quote: "bis 3.1.27", until: "2027-01-03", want: "2026-12-18..2027-01-03"},
		{name: "a run given as its first days and its end", quote: "Fr, Sa, So - bis 3.1.27", dates: d("2026-12-18", "2026-12-19", "2026-12-20"), until: "2027-01-03", want: "2026-12-18..2027-01-03"},
		{name: "three named days are dated", quote: "Fr, Sa, So", dates: d("2026-12-18", "2026-12-19", "2026-12-20"), want: "2026-12-18 2026-12-19 2026-12-20"},
		{name: "a short range is its days", quote: "18.12. - 20.12.", from: "2026-12-18", until: "2026-12-20", want: "2026-12-18 2026-12-19 2026-12-20"},
		{name: "a short range keeps only the named weekdays", quote: "Fr, Sa - bis 20.12.", from: "2026-12-18", until: "2026-12-20", want: "2026-12-18 2026-12-19"},
		{name: "a fourth day makes a run", quote: "17.12. - 20.12.", from: "2026-12-17", until: "2026-12-20", want: "2026-12-17..2026-12-20"},
		{name: "four listed days are a run", quote: "18.12., 19.12., 20.12. und 27.12.", dates: d("2026-12-18", "2026-12-19", "2026-12-20", "2026-12-27"), want: "2026-12-18..2026-12-27"},
		{name: "a weekday with its date", quote: "Sonntag, den 20. Dezember, 11 Uhr", dates: d("2026-12-20"), want: "2026-12-20"},
		{name: "an English date", quote: "Sun, December 27th at 4pm", dates: d("2026-12-27"), want: "2026-12-27"},
		{name: "a weekday after its date", quote: "20.12. (So)", dates: d("2026-12-20"), want: "2026-12-20"},
		{name: "weekdays shared by two dates", quote: "Sa + So, 19.12. + 20.12.", dates: d("2026-12-19", "2026-12-20"), want: "2026-12-19 2026-12-20"},
		{name: "a date without a weekday beside one with", quote: "Fr 18.12. und 24.12.", dates: d("2026-12-18", "2026-12-24"), want: "2026-12-18 2026-12-24"},
		{name: "a weekday range holds the day between", quote: "Fr-So 11-18 Uhr", dates: d("2026-12-19"), want: "2026-12-19"},
		{name: "a date over a year away in the year named", quote: "3.1.2028", dates: d("2028-01-03"), want: "2028-01-03"},
		{name: "a time is not a date", quote: "So 20.10 Uhr", dates: d("2026-12-20"), want: "2026-12-20"},
		{name: "a run until a weekday", quote: "noch bis So", until: "2026-12-20", want: "2026-12-18 2026-12-19 2026-12-20"},
		{name: "closing days are not opening days", quote: "täglich außer Mo, bis 3.1.27", from: "2026-12-18", until: "2027-01-03", want: "2026-12-18..2027-01-03"},
		{name: "weekdays until a date are their days", quote: "So bis 27.12.", from: "2026-12-20", until: "2026-12-27", want: "2026-12-20 2026-12-27"},
		{name: "three weekdays until a date are still dated", quote: "So bis 3.1.27", until: "2027-01-03", want: "2026-12-20 2026-12-27 2027-01-03"},
		{name: "a fourth weekday until a date makes a run", quote: "So bis 10.1.27", from: "2026-12-20", until: "2027-01-10", want: "2026-12-20..2027-01-10"},
		{name: "longer hours on a weekday are not its only day", quote: "täglich 10-18 Uhr, Sa bis 20 Uhr, bis 3.1.27", from: "2026-12-18", until: "2027-01-03", want: "2026-12-18..2027-01-03"},

		// No end stated: a run listed to the later of the period's end and
		// six days after its opening.
		{name: "a run already going with no end", quote: "seit 5. November, täglich", from: "2026-11-05", want: "2026-11-05..2026-12-20?"},
		{name: "an opening with no end", quote: "ab 27.12.", from: "2026-12-27", want: "2026-12-27..2027-01-02?"},
		{name: "an opening given as its only day", quote: "ab So, 27.12.", dates: d("2026-12-27"), want: "2026-12-27..2027-01-02?"},
		{name: "an opening on a weekday with no end", quote: "ab Sa", from: "2026-12-19", want: "2026-12-19..2026-12-25?"},
		{name: "an end the words give and the claim lacks", quote: "ab 27.12. bis 1.1.27", from: "2026-12-27"},
		{name: "dates partly over", quote: "12.12. und 19.12.", dates: d("2026-12-12", "2026-12-19"), want: "2026-12-12 2026-12-19"},

		// Weekdays with no end date count only for the issue's period.
		{name: "weekdays with no end date stop with the period", quote: "Fr, Sa, So", from: "2026-12-18", until: "2027-02-28", want: "2026-12-18 2026-12-19 2026-12-20"},
		{name: "weekdays with an open end stop with the period", quote: "Sa, So 11-18 Uhr", from: "2026-12-19", want: "2026-12-19 2026-12-20"},
		{name: "later weekdays are dropped", quote: "So 16 Uhr", dates: d("2026-12-20", "2026-12-27"), want: "2026-12-20"},
		{name: "a weekday only outside the period", quote: "So 16 Uhr", dates: d("2026-12-27")},

		// Date unclear.
		{name: "a weekday contradicting its date", quote: "Sa, 20.12.", dates: d("2026-12-20")},
		{name: "a weekday contradicting its date in a run", quote: "Fr 18.12. bis Sa 3.1.27", from: "2026-12-18", until: "2027-01-03"},
		{name: "a weekday the day given is not", quote: "So 16 Uhr", dates: d("2026-12-19")},
		{name: "a weekday beside a date elsewhere in the words", quote: "Sa 16 Uhr, 20.12.", dates: d("2026-12-20")},
		{name: "words not in the issue", quote: "Mo 21 Uhr im Keller", dates: d("2026-12-21")},
		{name: "no words", quote: " ", dates: d("2026-12-20")},
		{name: "over before the period", quote: "bis 6.12.", until: "2026-12-06"},
		{name: "a day before the period", quote: "Fr 11.12.", dates: d("2026-12-11")},
		{name: "another date than the words name", quote: "19.12.", dates: d("2026-12-20")},
		{name: "another year than the words name", quote: "bis 3.1.27", until: "2028-01-03"},
		{name: "a later end than the words name", quote: "bis 3.1.27", from: "2026-12-18", until: "2027-03-01"},
		{name: "an end before its start", quote: "18.12. - 20.12.", from: "2026-12-20", until: "2026-12-18"},
		{name: "a date that does not exist", quote: "So 16 Uhr", dates: d("2026-12-32")},
		{name: "no date at all", quote: "So 16 Uhr"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issue := "Unser Wochenende. Lichtermarkt am Kanal, " + tc.quote + ", Eintritt frei."
			if tc.name == "words not in the issue" {
				issue = "Unser Wochenende. Lichtermarkt am Kanal."
			}
			got, err := Check(Claim{Quote: tc.quote, Dates: tc.dates, From: tc.from, Until: tc.until}, issue, weekend)
			if show(got) != tc.want {
				t.Errorf("Check(%q) = %q (%v), want %q", tc.quote, show(got), err, tc.want)
			}
			if (err != nil) != (tc.want == "") {
				t.Errorf("Check(%q) error = %v, want one only when the date is unclear", tc.quote, err)
			}
		})
	}
}

// The words are compared as read, not byte for byte: Markdown emphasis and
// escapes, line breaks and typographic dashes are layout.
func TestQuotedWordsAreFoundThroughTheIssuesLayout(t *testing.T) {
	issue := "**Fr, Sa,\n So** – bis 3\\.1\\.27 | Orangerie"
	got, err := Check(Claim{Quote: "Fr, Sa, So - bis 3.1.27", Until: "2027-01-03"}, issue, weekend)
	if err != nil || show(got) != "2026-12-18..2027-01-03" {
		t.Errorf("Check = %q, %v", show(got), err)
	}
}

func TestIssuePeriod(t *testing.T) {
	// 23:30 UTC on Wednesday is already Thursday in Berlin.
	published := time.Date(2026, 12, 16, 23, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, start, end, want string
		stated                 bool
	}{
		{"the period the issue states", "2026-12-18", "2026-12-20", "2026-12-18..2026-12-20", true},
		{"one already begun", "2026-12-14", "2026-12-20", "2026-12-14..2026-12-20", true},
		{"none stated is the week from publication", "", "", "2026-12-17..2026-12-23", false},
		{"one ended before publication", "2025-12-18", "2025-12-20", "2026-12-17..2026-12-23", false},
		{"one far ahead", "2027-12-17", "2027-12-19", "2026-12-17..2026-12-23", false},
		{"one too long to place a weekday in", "2026-12-18", "2027-12-18", "2026-12-17..2026-12-23", false},
		{"one that ends before it starts", "2026-12-20", "2026-12-18", "2026-12-17..2026-12-23", false},
		{"nonsense", "Friday", "Sunday", "2026-12-17..2026-12-23", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, stated := IssuePeriod(tc.start, tc.end, published)
			if got := p.Start.Format(time.DateOnly) + ".." + p.End.Format(time.DateOnly); got != tc.want || stated != tc.stated {
				t.Errorf("IssuePeriod = %s, %v; want %s, %v", got, stated, tc.want, tc.stated)
			}
		})
	}
}

func TestClock(t *testing.T) {
	for in, want := range map[string]string{"16:00": "16:00", " 9:30 ": "09:30", "16 Uhr": "", "25:00": "", "": ""} {
		if got := Clock(in); got != want {
			t.Errorf("Clock(%q) = %q, want %q", in, got, want)
		}
	}
}
