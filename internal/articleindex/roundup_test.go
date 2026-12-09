package articleindex

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/sources"
)

type fakeTypes map[string]sources.Type

func (f fakeTypes) SourceType(_ context.Context, id string) (sources.Type, error) { return f[id], nil }

type fakeSplitter struct {
	items   []RoundupItem
	calls   int
	content string
}

func (f *fakeSplitter) SplitRoundup(_ context.Context, _, content string) ([]RoundupItem, error) {
	f.calls++
	f.content = content
	return f.items, nil
}

// blurbModel records the content each Summarize call read.
type blurbModel struct {
	fakeModel
	contents []string
}

func (m *blurbModel) Summarize(ctx context.Context, title, content string) (string, error) {
	m.contents = append(m.contents, content)
	return `{"kind":"news","claims":["c"],"entities":[]}`, nil
}

const issueHTML = `<p>Welcome to TLDR.</p>
<h2>Big Tech</h2>
<p><a href="https://go.dev/blog/go1.26?utm_source=tldr&amp;utm_medium=email">Go 1.26 released</a> ships a new GC.</p>
<p><a href="https://www.postgresql.org/about/news/19/">Postgres 19 beta</a> is out.</p>
<p>Rust 2027 edition planned, says the core team.</p>`

type roundupRun struct {
	store    *fakeStore
	splitter *fakeSplitter
	model    *blurbModel
	after    *recordingAfter
	svc      *Service
}

func newRoundupRun(typ sources.Type, items ...RoundupItem) roundupRun {
	r := roundupRun{
		store:    &fakeStore{records: map[string]Record{}},
		splitter: &fakeSplitter{items: items},
		model:    &blurbModel{fakeModel: fakeModel{tag: "tech", score: 4}},
		after:    &recordingAfter{},
	}
	r.svc = NewService(r.store, &fakeFetcher{text: "fetched"}, r.model, fakePreferences{"prefs"},
		WithCompleted(r.after), WithRoundups(fakeTypes{"7": typ}, r.splitter))
	return r
}

func issueRequest() Request {
	return Request{MinifluxEntryID: 40, SourceID: "7", CanonicalURL: "https://bridge.example/p/tldr-1209",
		Title: "TLDR 2026-12-09", BridgeContent: issueHTML}
}

var tldrItems = []RoundupItem{
	{Title: "Go 1.26 released", Blurb: "Go 1.26 ships a new GC.", LinksTo: "https://go.dev/blog/go1.26?utm_source=tldr&utm_medium=email"},
	{Title: "Postgres 19 beta", Blurb: "Postgres 19 beta is out.", LinksTo: "https://www.postgresql.org/about/news/19/"},
	{Title: "Rust 2027 edition", Blurb: "Rust 2027 edition planned, says the core team.", LinksTo: ""},
}

// items are the stored item Articles, in position order.
func (r roundupRun) items() []Record {
	var out []Record
	for _, rec := range r.store.records {
		if rec.Kind == KindRoundupItem {
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Position < out[j].Position })
	return out
}

func TestARoundupIssueWithNItemsBecomesNArticles(t *testing.T) {
	run := newRoundupRun(sources.Roundup, tldrItems...)
	issue, created, err := run.svc.Process(context.Background(), issueRequest())
	if err != nil || !created {
		t.Fatalf("Process: %+v, %v, %v", issue, created, err)
	}

	items := run.items()
	if len(items) != 3 {
		t.Fatalf("stored %d item Articles, want 3: %+v", len(items), run.store.records)
	}
	for i, item := range items {
		wantURL := "https://bridge.example/p/tldr-1209#" + string(rune('1'+i))
		if item.CanonicalURL != wantURL || item.Position != i+1 || item.ParentID != issue.ID {
			t.Errorf("item %d keyed %q at %d under %q, want %q under the issue %q", i, item.CanonicalURL, item.Position, item.ParentID, wantURL, issue.ID)
		}
		if item.Title != tldrItems[i].Title || item.SourceID != "7" || item.MinifluxEntryID != 40 {
			t.Errorf("item %d = %+v", i, item)
		}
		if item.Status != Complete || item.Score != 4 || item.Summary == "" {
			t.Errorf("item %d not enriched: %+v", i, item)
		}
	}
	// Each item is enriched from its own blurb, not the whole issue.
	if len(run.model.contents) != 3 || run.model.contents[1] != "Postgres 19 beta is out." {
		t.Errorf("summarized %q, want each blurb", run.model.contents)
	}
	// The issue itself is not an Article: it is completed as the split's claim.
	if issue.Kind != KindRoundupIssue || len(run.store.issues) != 1 || run.store.issues[0] != issue.ID {
		t.Errorf("issue %+v, completed issues %v", issue, run.store.issues)
	}
	// Only the items go on to Stories.
	if len(run.after.records) != 3 {
		t.Errorf("handed on %d records, want the 3 items", len(run.after.records))
	}
}

func TestAnItemRecordsTheURLItLinksTo(t *testing.T) {
	run := newRoundupRun(sources.Roundup, tldrItems...)
	if _, _, err := run.svc.Process(context.Background(), issueRequest()); err != nil {
		t.Fatal(err)
	}
	items := run.items()
	want := []string{"https://go.dev/blog/go1.26", "https://www.postgresql.org/about/news/19", ""}
	for i, item := range items {
		if item.LinksTo != want[i] {
			t.Errorf("item %d links to %q, want %q (tracking stripped)", i, item.LinksTo, want[i])
		}
	}
	if run.after.records[0].LinksTo != want[0] {
		t.Errorf("Stories got %+v, want its link", run.after.records[0])
	}
}

func TestALinkTheIssueDoesNotHoldIsDropped(t *testing.T) {
	run := newRoundupRun(sources.Roundup,
		RoundupItem{Title: "Invented", Blurb: "Go 1.26 ships a new GC.", LinksTo: "https://go.dev/made-up"})
	if _, _, err := run.svc.Process(context.Background(), issueRequest()); err != nil {
		t.Fatal(err)
	}
	if items := run.items(); len(items) != 1 || items[0].LinksTo != "" {
		t.Errorf("items = %+v, want the item kept without the invented link", items)
	}
}

func TestTheSplitReadsTheIssueWithItsLinks(t *testing.T) {
	run := newRoundupRun(sources.Roundup, tldrItems...)
	if _, _, err := run.svc.Process(context.Background(), issueRequest()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run.splitter.content, "](https://www.postgresql.org/about/news/19/)") || strings.Contains(run.splitter.content, "<p>") {
		t.Errorf("split read %q, want Markdown keeping the links", run.splitter.content)
	}
}

func TestAnItemWithoutATitleIsNamedByItsBlurb(t *testing.T) {
	run := newRoundupRun(sources.Roundup, RoundupItem{Blurb: "Rust 2027 edition planned, says the core team. More to come next year when the RFC lands.", LinksTo: ""})
	if _, _, err := run.svc.Process(context.Background(), issueRequest()); err != nil {
		t.Fatal(err)
	}
	if items := run.items(); len(items) != 1 || items[0].Title != "Rust 2027 edition planned, says the core team." {
		t.Errorf("items = %+v", items)
	}
}

func TestAVoiceNewsletterStillProducesOneArticle(t *testing.T) {
	for _, typ := range []sources.Type{sources.Voice, sources.Outlet, ""} {
		run := newRoundupRun(typ, tldrItems...)
		record, _, err := run.svc.Process(context.Background(), issueRequest())
		if err != nil {
			t.Fatal(err)
		}
		if run.splitter.calls != 0 || len(run.store.records) != 1 || record.Kind != KindArticle || record.Status != Complete {
			t.Errorf("%q: split %d times, %d records, %+v; want one ordinary Article", typ, run.splitter.calls, len(run.store.records), record)
		}
	}
}

func TestARedeliveredIssueDoesNotDuplicateItsItems(t *testing.T) {
	run := newRoundupRun(sources.Roundup, tldrItems...)
	for range 2 {
		if _, _, err := run.svc.Process(context.Background(), issueRequest()); err != nil {
			t.Fatal(err)
		}
	}
	if run.splitter.calls != 1 || len(run.items()) != 3 || len(run.after.records) != 3 {
		t.Errorf("split %d times, %d items, %d handed on; want one split of 3 items", run.splitter.calls, len(run.items()), len(run.after.records))
	}
}

func TestAnIssueWithNoItemsFails(t *testing.T) {
	run := newRoundupRun(sources.Roundup, RoundupItem{Title: "x", Blurb: "  "})
	issue, _, err := run.svc.Process(context.Background(), issueRequest())
	if err == nil || issue.Status != Failed || run.store.failed[issue.ID] == "" {
		t.Errorf("got %+v, %v; want the issue failed", issue, err)
	}
}
