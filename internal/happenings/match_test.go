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
	sameLink.URL = entry.URL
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
