package articleindex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/happenings"
	"github.com/felipeafreitas/agregado/internal/sources"
)

// fakeHappeningJudge says "same" of the pairs of titles it was given, and
// records every pair it is asked about.
type fakeHappeningJudge struct {
	same  map[[2]string]bool
	err   error
	asked [][2]string
}

func (f *fakeHappeningJudge) SameHappening(_ context.Context, stored happenings.Stored, entry happenings.Happening) (bool, error) {
	pair := [2]string{stored.Title, entry.Title}
	f.asked = append(f.asked, pair)
	return f.same[pair], f.err
}

// announce processes an issue published on the given December day that
// lists entries. Its text is their headlines, date words and links.
func (r *listingsRun) announce(t *testing.T, day int, entries ...ListingsEntry) []happenings.Happening {
	t.Helper()
	var html strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&html, `<h2><a href="%s">%s</a></h2><p>%s</p>`, e.Link, e.Headline, e.DateText)
	}
	r.extractor.listings = Listings{Entries: entries}
	published := time.Date(2026, 12, day, 8, 0, 0, 0, time.UTC)
	issue, _, err := r.svc.Process(context.Background(), Request{MinifluxEntryID: int64(day), SourceID: "7", PublishedAt: &published,
		CanonicalURL: fmt.Sprintf("https://bridge.example/p/%d-%s", day, entries[0].Title), Title: "What's on", BridgeContent: html.String()})
	if err != nil {
		t.Fatal(err)
	}
	return r.saved.saved[issue.ID]
}

func lanterns(title, headline, from, until, words, venue, link string) ListingsEntry {
	return ListingsEntry{Title: title, Headline: headline, DateText: words, From: from, Until: until, Venue: venue, Link: link}
}

func TestARunRepeatedInTheNextIssueIsOneHappening(t *testing.T) {
	run := newListingsRun(sources.Listings, Listings{}, nil)
	run.judge.same = map[[2]string]bool{{"Lantern garden", "Garden of lanterns"}: true}
	run.announce(t, 10, lanterns("Lantern garden", "Leuchtgarten", "2026-12-10", "2026-12-27", "10.12. - 27.12.", "Orangerie, Lichtenrade", "https://weekend.example/c/1"))
	second := run.announce(t, 17, lanterns("Garden of lanterns", "Leuchtgarten", "2026-12-10", "2027-01-03", "10.12. - 3.1.27", "Orangerie Berlin", "https://weekend.example/c/2"))

	if len(run.saved.stored) != 1 {
		t.Fatalf("stored %+v, want one Happening", run.saved.stored)
	}
	got := run.saved.stored[0]
	if got.Title != "Lantern garden" || got.URL != "https://weekend.example/c/1" || got.When.End.Format(time.DateOnly) != "2027-01-03" {
		t.Errorf("stored %+v, want the first title and link, until the later end", got)
	}
	// The second issue's own headline and link are kept with its announcement.
	if a := second[0].Announced; a.URL != "https://weekend.example/c/2" || a.Headline != "Leuchtgarten" {
		t.Errorf("announced as %+v", a)
	}
	if len(run.judge.asked) != 1 {
		t.Errorf("asked %v, want one question", run.judge.asked)
	}
}

func TestAGermanAndAnEnglishEntryForOneShowAreOneHappening(t *testing.T) {
	run := newListingsRun(sources.Listings, Listings{}, nil)
	run.judge.same = map[[2]string]bool{{"The Paper Owls: Night Flight", "Night Flight by The Paper Owls"}: true}
	run.announce(t, 16, ListingsEntry{Title: "The Paper Owls: Night Flight", Headline: "Die Papiereulen fliegen wieder", DateText: "20.12.", Dates: []string{"2026-12-20"},
		Venue: "Tempodrom, Kreuzberg", Link: "https://weekend.example/c/owls"})
	run.announce(t, 17, ListingsEntry{Title: "Night Flight by The Paper Owls", Headline: "The Paper Owls are back", DateText: "20 December", Dates: []string{"2026-12-20"},
		Venue: "Tempodrom Berlin", Link: "https://cityguide.example/owls"})
	if len(run.saved.stored) != 1 {
		t.Fatalf("stored %+v, want one Happening", run.saved.stored)
	}
	if got := run.saved.stored[0].Headlines; !slices.Equal(got, []string{"Die Papiereulen fliegen wieder", "The Paper Owls are back"}) {
		t.Errorf("announced under %v, want both headlines", got)
	}
}

func TestDifferentShowsAtOneVenueOnOneDayStaySeparate(t *testing.T) {
	run := newListingsRun(sources.Listings, Listings{}, nil)
	entry := func(title string) ListingsEntry {
		return ListingsEntry{Title: title, Headline: title, DateText: "20.12.", Dates: []string{"2026-12-20"}, Venue: "Tempodrom", Link: "https://weekend.example/c/x"}
	}
	run.announce(t, 16, entry("The Paper Owls"))
	run.announce(t, 17, entry("Circus Halbmond"))
	if len(run.saved.stored) != 2 || len(run.judge.asked) != 1 {
		t.Errorf("stored %+v after asking %v, want two Happenings and one question", run.saved.stored, run.judge.asked)
	}
}

func TestNoModelCallWithoutTheSameVenueOnOverlappingDates(t *testing.T) {
	run := newListingsRun(sources.Listings, Listings{}, nil)
	entry := func(day, venue string) ListingsEntry {
		return ListingsEntry{Title: "The Paper Owls", Headline: "The Paper Owls", DateText: day + ".12.", Dates: []string{"2026-12-" + day}, Venue: venue, Link: "https://weekend.example/c/x"}
	}
	run.announce(t, 16, entry("20", "Tempodrom"))
	unclear := entry("20", "Tempodrom")
	unclear.Dates = nil
	run.announce(t, 17, entry("21", "Tempodrom"), entry("20", "Lindenkirche"), entry("20", ""), unclear)
	if len(run.saved.stored) != 5 || len(run.judge.asked) != 0 {
		t.Errorf("stored %d Happenings after asking %v, want 5 and no question", len(run.saved.stored), run.judge.asked)
	}
}

// An issue lists a thing once, so its entries are never compared with each
// other, and only one of them can be a given stored Happening.
func TestEntriesOfOneIssueAreNeverMerged(t *testing.T) {
	run := newListingsRun(sources.Listings, Listings{}, nil)
	entry := ListingsEntry{Title: "Matinee", Headline: "Matinee", DateText: "20.12.", Dates: []string{"2026-12-20"}, Venue: "Tempodrom", Link: "https://weekend.example/c/x"}
	run.judge.same = map[[2]string]bool{{"Matinee", "Matinee"}: true}
	run.announce(t, 16, entry, entry)
	if len(run.saved.stored) != 2 || len(run.judge.asked) != 0 {
		t.Fatalf("stored %d after asking %v, want 2 and no question", len(run.saved.stored), run.judge.asked)
	}
	entry.Link = "https://weekend.example/c/y"
	again := run.announce(t, 17, entry, entry)
	if len(run.saved.stored) != 2 || again[0].ID == again[1].ID {
		t.Errorf("stored %d, matched %q and %q; want each entry matched to its own", len(run.saved.stored), again[0].ID, again[1].ID)
	}
}

func TestAFailedMatchKeepsBoth(t *testing.T) {
	var logs bytes.Buffer
	saved := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(saved)
	entry := ListingsEntry{Title: "The Paper Owls", Headline: "The Paper Owls", DateText: "20.12.", Dates: []string{"2026-12-20"}, Venue: "Tempodrom", Link: "https://weekend.example/c/x"}
	for name, breakIt := range map[string]func(*listingsRun){
		"the call":   func(r *listingsRun) { r.judge.err = errors.New("quota") },
		"the lookup": func(r *listingsRun) { r.saved.findErr = errors.New("database") },
	} {
		logs.Reset()
		run := newListingsRun(sources.Listings, Listings{}, nil)
		breakIt(&run)
		run.announce(t, 16, entry)
		run.announce(t, 17, entry)
		if len(run.saved.stored) != 2 || !strings.Contains(logs.String(), "keeping both") {
			t.Errorf("%s: stored %d Happenings, logs %s; want both kept and a warning", name, len(run.saved.stored), logs.String())
		}
	}
}
