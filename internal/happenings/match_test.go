package happenings

import (
	"testing"
	"time"
)

func december(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func onDays(ds ...int) When {
	days := make([]time.Time, len(ds))
	for i, d := range ds {
		days[i] = december(d)
	}
	return When{Start: days[0], End: days[len(days)-1], Days: days}
}

func run(from, until int) When { return When{Start: december(from), End: december(until)} }

func stored(id, venue string, when When) Stored {
	return Stored{Happening: Happening{ID: id, Title: "Stored " + id, Venue: venue, When: when}}
}

func TestVenuesMatchHoweverANewsletterWritesThem(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"Tempodrom, Kreuzberg", "Tempodrom Berlin", true},
		{"Tempodrom", "TEMPODROM", true},
		{"Tempodrom in Berlin-Kreuzberg", "Tempodrom (Möckernstr. 10, 10963 Berlin)", true},
		{"Lindenhalle, Möckernstr. 10", "Lindenhalle, Möckernstraße 10-12", true},
		{"Theater Köpenick", "Theater Koepenick", true},
		{"Theater Köpenick", "Theater Köpenick", true}, // decomposed
		{"Café Größenwahn", "Cafe Grossenwahn", true},
		{"SO36", "SO 36", true},
		{"Kulturbrauerei, Prenzlauer Berg", "Kultur-Brauerei, Pankow", true}, // a quarter and its borough
		{"Großer Saal, Philharmonie", "Berliner Philharmonie", true},
		{"The Orangery", "Orangery", true},
		{"Rathaus Schöneberg", "Rathaus Schöneberg, Berlin", true},
		// One name may be the start of the other.
		{"Volksbühne", "Volksbühne am Rosa-Luxemburg-Platz", true},
		{"Volksbühne, Mitte", "Volksbuehne am Rosa-Luxemburg-Platz (Linienstr. 227)", true},
		{"SO36", "SO 36 Klub", true},
		{"Deutsches Theater", "Deutsches Theater Kammerspiele", true},

		{"Bühne am Rosa-Luxemburg-Platz", "Volksbühne am Rosa-Luxemburg-Platz", false},
		{"Volks", "Volksbühne am Rosa-Luxemburg-Platz", false}, // whole words
		{"Theater", "Theater am Potsdamer Platz", false},
		{"Kino", "Kino International", false},
		{"Haus", "Haus der Kulturen der Welt", false},
		{"Neue Galerie", "Neue Galerie im Hof", false},
		{"Museum", "Museum für Naturkunde", false},
		{"Alt-Treptow", "Alte Münze", false},
		{"Kreuzberg", "Kreuzberg Museum", false},
		{"Mitte", "Mittelpunktbibliothek", false},
		{"Friedrichsfelde", "Friedrichsfelde Schloss", false},
		{"Theater Köpenick", "Theater am Potsdamer Platz", false},
		{"Volksbühne Neukölln", "Volksbühne Mitte am Rosa-Luxemburg-Platz", false},
		// A translated name is another name.
		{"Botanischer Garten", "Botanical Garden", false},

		{"Tempodrom", "Lindenkirche", false},
		{"Deutsches Theater", "Theater", false},
		{"Rathaus Schöneberg", "Rathaus Neukölln", false},
		{"Großer Saal, Philharmonie", "Großer Saal, Konzerthaus", false},
		// A city or a quarter is not a venue, and an unknown one matches none.
		{"Berlin", "Berlin", false},
		{"Kreuzberg", "Berlin-Kreuzberg", false},
		{"", "", false},
		{"", "Tempodrom", false},
	}
	for _, tt := range tests {
		entry := Happening{Venue: tt.a, When: onDays(20)}
		for _, venues := range [][2]string{{tt.a, tt.b}, {tt.b, tt.a}} {
			entry.Venue = venues[0]
			if got := len(Candidates(entry, []Stored{stored("1", venues[1], onDays(20))})) == 1; got != tt.want {
				t.Errorf("%q and %q: candidate = %v, want %v", venues[0], venues[1], got, tt.want)
			}
		}
	}
}

func TestOnlyOverlappingDatesMakeACandidate(t *testing.T) {
	tests := map[string]struct {
		a, b When
		want bool
	}{
		"the same day":                     {onDays(20), onDays(20), true},
		"one day of several":               {onDays(18, 20), onDays(20), true},
		"days between the other's days":    {onDays(18, 20), onDays(19), false},
		"different days":                   {onDays(19), onDays(20), false},
		"a day within a run":               {onDays(20), run(10, 31), true},
		"a run between a Happening's days": {onDays(5, 31), run(10, 20), false},
		"a day after a run":                {onDays(21), run(10, 20), false},
		"runs sharing their last day":      {run(10, 20), run(20, 31), true},
		"runs apart":                       {run(1, 9), run(10, 20), false},
		"date unclear":                     {When{}, run(1, 31), false},
		"both date unclear":                {When{}, When{}, false},
	}
	for name, tt := range tests {
		for _, w := range [][2]When{{tt.a, tt.b}, {tt.b, tt.a}} {
			got := len(Candidates(Happening{Venue: "Tempodrom", When: w[0]}, []Stored{stored("1", "Tempodrom", w[1])})) == 1
			if got != tt.want {
				t.Errorf("%s: candidate = %v, want %v", name, got, tt.want)
			}
		}
	}
}

func TestTheLikeliestCandidatesComeFirstAndAreFew(t *testing.T) {
	entry := Happening{Venue: "Tempodrom", When: onDays(20), URL: "https://tempodrom.example/show", Announced: Announcement{Headline: "Die Lichter"}}
	all := []Stored{}
	for _, id := range []string{"1", "2", "3", "4", "5", "6"} {
		all = append(all, stored(id, "Tempodrom", onDays(20)))
	}
	sameLink, sameHeadline := stored("link", "Tempodrom", onDays(20)), stored("headline", "Tempodrom", onDays(20))
	sameLink.URL = "http://tempodrom.example/show/" // the same page, written otherwise
	sameHeadline.Headlines = []string{"Other", "DIE LICHTER"}
	got := Candidates(entry, append(all, sameLink, sameHeadline))
	if len(got) != MaxCandidates || got[0].ID != "link" || got[1].ID != "headline" || got[2].ID != "1" {
		t.Errorf("candidates = %+v, want the same link, the same headline, then the rest, %d in all", got, MaxCandidates)
	}
}

func TestAMatchKeepsTheStoredHappeningAndWidensItsDates(t *testing.T) {
	tests := map[string]struct{ stored, entry, want When }{
		"a run now said to end later":     {run(10, 20), run(10, 31), run(10, 31)},
		"a run whose end the entry lacks": {run(10, 31), run(18, 27), run(10, 31)},
		"another day named":               {onDays(18), onDays(18, 19), onDays(18, 19)},
		"more days than are dated":        {onDays(1, 2, 20), onDays(20, 21), run(1, 21)},
		"a day of a run":                  {onDays(20), run(18, 31), run(18, 31)},
	}
	for name, tt := range tests {
		got := Merge(Stored{Happening: Happening{ID: "1", When: tt.stored}}, Happening{When: tt.entry}).When
		if !got.Start.Equal(tt.want.Start) || !got.End.Equal(tt.want.End) || len(got.Days) != len(tt.want.Days) {
			t.Errorf("%s: %+v, want %+v", name, got, tt.want)
		}
	}

	known := Stored{Happening: Happening{ID: "1", Title: "Lights", Venue: "Tempodrom", When: onDays(20), Announced: Announcement{Headline: "Die Lichter"}}}
	entry := Happening{Title: "The Lights", Description: "A show.", Venue: "Tempodrom Berlin", District: "Kreuzberg", URL: "https://tempodrom.example/show",
		Time: "20:00", When: onDays(20), Announced: Announcement{Headline: "The Lights at Tempodrom"}}
	got := Merge(known, entry)
	if got.ID != "1" || got.Title != "Lights" || got.Venue != "Tempodrom" {
		t.Errorf("merged = %+v, want what was stored kept", got)
	}
	if got.Description != "A show." || got.District != "Kreuzberg" || got.URL != entry.URL || got.Time != "20:00" {
		t.Errorf("merged = %+v, want what was missing filled in", got)
	}
	if got.Announced != entry.Announced {
		t.Errorf("announced as %+v, want the new announcement", got.Announced)
	}
	known.Time = "19:00"
	if got := Merge(known, entry); got.Time != "19:00" {
		t.Errorf("time = %q, want the stored one", got.Time)
	}
}

// What an issue leaves unsaid is no evidence against what another says. Each
// case is the words of two issues, a week apart, about one thing.
func TestAMatchPrefersStatedDatesToAssumedOnes(t *testing.T) {
	next := Period{Start: date("2026-12-25"), End: date("2026-12-27")}
	read := func(period Period, c Claim) When {
		t.Helper()
		w, err := Check(c, c.Quote, period)
		if err != nil {
			t.Fatalf("Check(%q): %v", c.Quote, err)
		}
		return w
	}
	from19 := read(weekend, Claim{Quote: "19.12. - 3.1.27", From: "2026-12-19", Until: "2027-01-03"})
	from18 := read(weekend, Claim{Quote: "18. bis 31. Dezember", From: "2026-12-18", Until: "2026-12-31"})
	until := read(weekend, Claim{Quote: "bis 3.1.27", Until: "2027-01-03"})
	weekdays := read(weekend, Claim{Quote: "Fr, Sa, So - bis 3.1.27", From: "2026-12-18", Until: "2027-01-03"})
	thisWeekend := read(weekend, Claim{Quote: "noch bis So", Until: "2026-12-20"})
	since := read(weekend, Claim{Quote: "seit 5. November, täglich", From: "2026-11-05"})
	sinceAgain := read(next, Claim{Quote: "seit 5. November, täglich", From: "2026-11-05"})
	opened := read(weekend, Claim{Quote: "ab 18.12.", From: "2026-12-18"})
	sunday := read(weekend, Claim{Quote: "So 16 Uhr", Dates: []string{"2026-12-20"}})
	for name, tt := range map[string]struct {
		a, b When
		want string
	}{
		"no start does not move an opening":               {from19, until, "2026-12-19..2027-01-03"},
		"weekdays it is on do not either":                 {from19, weekdays, "2026-12-19..2027-01-03"},
		"nor do days counted from the issue's period":     {from19, thisWeekend, "2026-12-19..2027-01-03"},
		"a stated earlier opening does":                   {from19, from18, "2026-12-18..2027-01-03"},
		"of two with no end the later listing holds":      {since, sinceAgain, "2026-11-05..2026-12-27?"},
		"a stated end is adopted":                         {since, until, "2026-11-05..2027-01-03"},
		"a stated end is adopted when it is a short stay": {sinceAgain, thisWeekend, "2026-11-05..2026-12-20"},
		"an end that leaves three days makes it dated":    {opened, thisWeekend, "2026-12-18 2026-12-19 2026-12-20"},
		"a day it is on is not its end":                   {since, sunday, "2026-11-05..2026-12-20?"},
	} {
		for _, w := range [][2]When{{tt.a, tt.b}, {tt.b, tt.a}} {
			if got := show(Merge(Stored{Happening: Happening{When: w[0]}}, Happening{When: w[1]}).When); got != tt.want {
				t.Errorf("%s: %s and %s = %s, want %s", name, show(w[0]), show(w[1]), got, tt.want)
			}
		}
	}
}
