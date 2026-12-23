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

type fakeExtractor struct {
	listings  Listings
	err       error
	calls     int
	content   string
	published time.Time
}

func (f *fakeExtractor) ExtractListings(_ context.Context, _, content string, published time.Time) (Listings, error) {
	f.calls++
	f.content, f.published = content, published
	return f.listings, f.err
}

// fakeHappenings keeps the Happenings saved, by issue id, and the stored
// ones as they stand after every issue.
type fakeHappenings struct {
	saved   map[string][]happenings.Happening
	stored  []happenings.Stored
	err     error
	findErr error
}

func (f *fakeHappenings) Overlapping(_ context.Context, from, until time.Time) ([]happenings.Stored, error) {
	var out []happenings.Stored
	for _, s := range f.stored {
		if !s.When.Unclear() && !s.When.Start.After(until) && !s.When.End.Before(from) {
			out = append(out, s)
		}
	}
	return out, f.findErr
}

func (f *fakeHappenings) SaveHappenings(_ context.Context, issueID string, found []happenings.Happening) error {
	if f.err != nil {
		return f.err
	}
	f.saved[issueID] = append(f.saved[issueID], found...)
	for _, h := range found {
		i := slices.IndexFunc(f.stored, func(s happenings.Stored) bool { return s.ID == h.ID })
		if i < 0 {
			h.ID = fmt.Sprint("h", len(f.stored)+1)
			f.stored, i = append(f.stored, happenings.Stored{}), len(f.stored)
		}
		f.stored[i] = happenings.Stored{Happening: h, Headlines: append(f.stored[i].Headlines, h.Announced.Headline)}
	}
	return nil
}

// fakeLinks resolves the links it knows and fails on any other.
type fakeLinks map[string]string

func (f fakeLinks) Resolve(_ context.Context, link string) (string, error) {
	if to, ok := f[link]; ok {
		return to, nil
	}
	return "", errors.New("no answer")
}

// An invented issue in the style of a what's-on newsletter, covering
// 18.12. - 20.12.26.
const weekendIssueHTML = `<h1>Unser Wochenende: 18.12. - 20.12.26</h1>
<p>Lichter, Orgel und ein Flohmarkt.</p>
<h2><a href="https://click.weekend.example/c/one">Orgelklänge in der Lindenkirche</a></h2>
<p>Barockmusik bei Kerzenschein.<br>Lindenkirche, Friedenau | <strong>So 16 Uhr</strong></p>
<h2><a href="https://click.weekend.example/c/two">Leuchtgarten in der Orangerie</a></h2>
<p>Tausend Laternen im Park.<br>Alte Orangerie, Lichtenrade | <strong>Fr, Sa, So – bis 3.1.27</strong></p>
<h2>Flohmarkt am Speicher</h2>
<p>Trödel und Glühwein. Speicherhof, Moabit | Sa, 20.12.</p>`

var weekendListings = Listings{
	PeriodStart: "2026-12-18", PeriodEnd: "2026-12-20",
	Entries: []ListingsEntry{
		{Title: "Organ music at the Lindenkirche", Description: "Baroque music by candlelight.", Headline: "Orgelklänge in der Lindenkirche",
			DateText: "So 16 Uhr", Dates: []string{"2026-12-20"}, Time: "16:00", Venue: "Lindenkirche", District: "Friedenau", Link: "https://click.weekend.example/c/one"},
		{Title: "Lantern garden at the Orangerie", Description: "A thousand lanterns in the park.", Headline: "Leuchtgarten in der Orangerie",
			DateText: "Fr, Sa, So - bis 3.1.27", From: "2026-12-18", Until: "2027-01-03", Venue: "Alte Orangerie", District: "Lichtenrade", Link: "https://click.weekend.example/c/two"},
		{Title: "Flea market at the Speicher", Headline: "Flohmarkt am Speicher",
			DateText: "Sa, 20.12.", Dates: []string{"2026-12-20"}, Time: "10:00", Venue: "Speicherhof", District: "Moabit"},
	},
}

type listingsRun struct {
	store     *fakeStore
	extractor *fakeExtractor
	saved     *fakeHappenings
	judge     *fakeHappeningJudge
	model     *fakeModel
	after     *recordingAfter
	svc       *Service
}

func newListingsRun(typ sources.Type, found Listings, links fakeLinks) listingsRun {
	r := listingsRun{
		store:     &fakeStore{records: map[string]Record{}},
		extractor: &fakeExtractor{listings: found},
		saved:     &fakeHappenings{saved: map[string][]happenings.Happening{}},
		judge:     &fakeHappeningJudge{},
		model:     &fakeModel{summary: `{"kind":"news","claims":["c"],"entities":[]}`, tag: "culture", score: 4},
		after:     &recordingAfter{},
	}
	r.svc = NewService(r.store, &fakeFetcher{text: "fetched"}, r.model, fakePreferences{"prefs"}, WithCompleted(r.after),
		WithRoundups(fakeTypes{"7": typ}, &fakeSplitter{items: tldrItems}), WithListings(fakeTypes{"7": typ}, r.extractor, r.saved, r.judge, links))
	return r
}

func weekendRequest() Request {
	published := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	return Request{MinifluxEntryID: 41, SourceID: "7", CanonicalURL: "https://bridge.example/p/weekend-51",
		Title: "Unser Wochenende", PublishedAt: &published, BridgeContent: weekendIssueHTML}
}

func TestAListingsIssueBecomesHappeningsAndNoArticle(t *testing.T) {
	run := newListingsRun(sources.Listings, weekendListings, fakeLinks{
		"https://click.weekend.example/c/one": "https://lindenkirche.example/orgel?utm_source=weekend&date=20",
	})
	issue, created, err := run.svc.Process(context.Background(), weekendRequest())
	if err != nil || !created || issue.Kind != KindListingsIssue || issue.Status != Complete {
		t.Fatalf("Process = %+v, %v, %v", issue, created, err)
	}
	// The issue row is the only record, never enriched and never handed on.
	if len(run.store.records) != 1 || run.model.calls != 0 || len(run.after.records) != 0 {
		t.Errorf("%d records, %d Article model calls, %d handed on; want the issue alone", len(run.store.records), run.model.calls, len(run.after.records))
	}

	got := run.saved.saved[issue.ID]
	if len(got) != 3 {
		t.Fatalf("saved %d Happenings, want 3: %+v", len(got), got)
	}
	day := func(d time.Time) string { return d.Format(time.DateOnly) }

	organ := got[0]
	if organ.Title != "Organ music at the Lindenkirche" || organ.Description != "Baroque music by candlelight." || organ.Venue != "Lindenkirche" || organ.District != "Friedenau" {
		t.Errorf("organ = %+v", organ)
	}
	if organ.When.Unclear() || organ.When.Run() || day(organ.When.Start) != "2026-12-20" || organ.Time != "16:00" {
		t.Errorf("organ is on %+v at %q, want 2026-12-20 16:00", organ.When, organ.Time)
	}
	if organ.Announced.Headline != "Orgelklänge in der Lindenkirche" || organ.Announced.DateText != "So 16 Uhr" ||
		day(organ.Announced.Period.Start) != "2026-12-18" || day(organ.Announced.Period.End) != "2026-12-20" {
		t.Errorf("organ announced as %+v", organ.Announced)
	}

	if lanterns := got[1]; !lanterns.When.Run() || day(lanterns.When.End) != "2027-01-03" || lanterns.Time != "" {
		t.Errorf("lanterns = %+v, want a run ending 2027-01-03", lanterns)
	}
	// 20.12.26 is a Sunday: kept, but date unclear, with the words.
	if market := got[2]; !market.When.Unclear() || market.Time != "" || market.Announced.DateText != "Sa, 20.12." {
		t.Errorf("market = %+v, want it date unclear", market)
	}

	// The final address without tracking; the original when it cannot be
	// followed; none when the issue gives none.
	for i, want := range []string{"https://lindenkirche.example/orgel?date=20", "https://click.weekend.example/c/two", ""} {
		if got[i].URL != want {
			t.Errorf("Happening %d links to %q, want %q", i, got[i].URL, want)
		}
	}
	if !strings.Contains(run.extractor.content, "](https://click.weekend.example/c/one)") || strings.Contains(run.extractor.content, "<p>") {
		t.Errorf("extract read %q, want Markdown keeping the links", run.extractor.content)
	}
	if !run.extractor.published.Equal(*weekendRequest().PublishedAt) {
		t.Errorf("read against %v, want the published date", run.extractor.published)
	}
}

// The address is one to click, so what is no tracking parameter stays as it is.
func TestAResolvedLinkKeepsItsRouteAndPath(t *testing.T) {
	for final, want := range map[string]string{
		"https://hall.example/?utm_source=weekend#/show/12": "https://hall.example/#/show/12",
		"https://hall.example/AC%2FDC/?12345":               "https://hall.example/AC%2FDC/?12345",
	} {
		run := newListingsRun(sources.Listings, weekendListings, fakeLinks{"https://click.weekend.example/c/one": final})
		issue, _, err := run.svc.Process(context.Background(), weekendRequest())
		if err != nil {
			t.Fatal(err)
		}
		if got := run.saved.saved[issue.ID][0].URL; got != want {
			t.Errorf("%s is stored as %q, want %q", final, got, want)
		}
	}
}

func TestWordsNotInTheIssueGiveDateUnclearAndAreLogged(t *testing.T) {
	var logs bytes.Buffer
	saved := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(saved)

	run := newListingsRun(sources.Listings, Listings{PeriodStart: "2026-12-18", PeriodEnd: "2026-12-20", Entries: []ListingsEntry{
		{Title: "Organ music", DateText: "Sa 20 Uhr", Dates: []string{"2026-12-19"}, Time: "20:00"},
	}}, nil)
	issue, _, err := run.svc.Process(context.Background(), weekendRequest())
	if err != nil {
		t.Fatal(err)
	}
	if got := run.saved.saved[issue.ID]; len(got) != 1 || !got[0].When.Unclear() {
		t.Errorf("saved %+v, want one Happening, date unclear", got)
	}
	if !strings.Contains(logs.String(), "date unclear") || !strings.Contains(logs.String(), "not in the issue") {
		t.Errorf("logs = %s, want the failed check", logs.String())
	}
}

func TestAnEntrysInventedLinkIsDroppedAndNeverFollowed(t *testing.T) {
	const invented = "https://invented.example/organ"
	run := newListingsRun(sources.Listings, Listings{Entries: []ListingsEntry{
		{Headline: "Orgelklänge in der Lindenkirche", DateText: "So 16 Uhr", Dates: []string{"2026-12-20"}, Link: invented},
		{Title: "  ", Headline: ""},
	}}, fakeLinks{invented: invented})
	issue, _, err := run.svc.Process(context.Background(), weekendRequest())
	if err != nil {
		t.Fatal(err)
	}
	// An entry with no title takes its headline; one with neither is nothing.
	if got := run.saved.saved[issue.ID]; len(got) != 1 || got[0].URL != "" || got[0].Title != "Orgelklänge in der Lindenkirche" {
		t.Errorf("saved %+v, want one Happening with no link", got)
	}
}

func TestARedeliveredListingsIssueAddsNothing(t *testing.T) {
	run := newListingsRun(sources.Listings, weekendListings, nil)
	first, _, err := run.svc.Process(context.Background(), weekendRequest())
	if err != nil {
		t.Fatal(err)
	}
	again, created, err := run.svc.Process(context.Background(), weekendRequest())
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("second Process = %+v, %v, %v", again, created, err)
	}
	if run.extractor.calls != 1 || len(run.saved.saved[first.ID]) != 3 {
		t.Errorf("extracted %d times, %d Happenings; want once and 3", run.extractor.calls, len(run.saved.saved[first.ID]))
	}
}

func TestOtherSourceTypesProduceNoHappenings(t *testing.T) {
	for _, typ := range []sources.Type{sources.Voice, sources.Outlet, sources.Roundup, ""} {
		run := newListingsRun(typ, weekendListings, nil)
		record, _, err := run.svc.Process(context.Background(), weekendRequest())
		if err != nil {
			t.Fatal(err)
		}
		want := KindArticle
		if typ == sources.Roundup {
			want = KindRoundupIssue
		}
		if run.extractor.calls != 0 || len(run.saved.saved) != 0 || record.Kind != want || len(run.after.records) == 0 {
			t.Errorf("%q: %+v, extracted %d times; want it as before", typ, record, run.extractor.calls)
		}
	}
}

func TestAListingsIssueThatCannotBeReadFails(t *testing.T) {
	for name, breakIt := range map[string]func(*listingsRun){
		"no entries":      func(r *listingsRun) { r.extractor.listings = Listings{} },
		"the model fails": func(r *listingsRun) { r.extractor.err = errors.New("quota") },
		"the save fails":  func(r *listingsRun) { r.saved.err = errors.New("database") },
	} {
		run := newListingsRun(sources.Listings, weekendListings, nil)
		breakIt(&run)
		issue, _, err := run.svc.Process(context.Background(), weekendRequest())
		if err == nil || issue.Status != Failed || run.store.failed[issue.ID] == "" {
			t.Errorf("%s: got %+v, %v; want the issue failed", name, issue, err)
		}
	}
}
