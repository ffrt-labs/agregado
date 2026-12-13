package pwa

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
)

func pastEdition() digestartifact.Artifact {
	a := edition()
	a.Date = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	a.Items = append([]digestartifact.Item{{Candidate: digestartifact.Candidate{Article: digestartifact.Article{
		ID: "summit", Kind: digestartifact.KindStory, Title: "Leaders meet", Coverage: 3,
	}}, Section: digestartifact.SectionHeadlines, Lede: "Leaders met in Lisbon."}}, a.Items...)
	return a
}

func TestAPastEditionRendersAsTheEditionDid(t *testing.T) {
	f := newFixture()
	f.editions.past = []digestartifact.Artifact{pastEdition()}
	w := f.serve(get("/e/2026-12-02"))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	for _, want := range []string{
		"December 2, 2026", "Headlines", `href="/e/2026-12-02/s/summit" data-article`, "Leaders met in Lisbon.",
		"For you", `href="/articles/` + articleID + `" data-article`, "Alpha claim one.",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("past Edition misses %q:\n%s", want, body)
		}
	}
}

func TestAPastEditionSavedBeforeStoriesShowsItsArticles(t *testing.T) {
	f := newFixture()
	old := edition()
	old.Date = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	f.editions.past = []digestartifact.Artifact{old}
	body := f.serve(get("/e/2026-10-01")).Body.String()
	if !strings.Contains(body, "October 1, 2026") || !strings.Contains(body, `href="/articles/b"`) || strings.Contains(body, "Headlines") {
		t.Fatalf("old Edition:\n%s", body)
	}
}

func TestAnUnknownOrMalformedEditionDateIsNotFound(t *testing.T) {
	f := newFixture()
	for _, path := range []string{"/e/2026-12-03", "/e/yesterday"} {
		if w := f.serve(get(path)); w.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d", path, w.Code)
		}
	}
}

func TestPastEditionsAreListedNewestFirstLinkingToTheirPages(t *testing.T) {
	f := newFixture()
	older := edition()
	older.Date = time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	f.editions.past = []digestartifact.Artifact{older, pastEdition()}
	body := f.serve(get("/editions")).Body.String()
	newer := strings.Index(body, `href="/e/2026-12-02"`)
	old := strings.Index(body, `href="/e/2026-11-30"`)
	if newer < 0 || old < 0 || newer > old {
		t.Fatalf("Editions list:\n%s", body)
	}
	// Grouped by month: the month names the year, each row its day.
	if !strings.Contains(body, "December 2026") || !strings.Contains(body, "Wednesday, December 2") || !strings.Contains(body, "November 2026") {
		t.Fatalf("Editions list misses the date or its month:\n%s", body)
	}
}

func TestEveryPageLinksToPastEditionsAndSearch(t *testing.T) {
	body := newFixture().serve(get("/")).Body.String()
	if !strings.Contains(body, `href="/editions"`) || !strings.Contains(body, `action="/search"`) {
		t.Fatalf("header:\n%s", body)
	}
}

type fakeReadState map[string]bool

func (f fakeReadState) Read(_ context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if f[id] {
			out[id] = true
		}
	}
	return out, nil
}

func TestItemsOpenedInAnyEditionShowAsReadOnEveryEditionPage(t *testing.T) {
	f := newFixture()
	f.editions.past = []digestartifact.Artifact{pastEdition()}
	f.editions.artifact, f.editions.found = edition(), true
	// Opened from another Edition's page: the Open is the item's, not the page's.
	f.read = fakeReadState{"summit": true, articleID: true}
	for _, path := range []string{"/e/2026-12-02", "/"} {
		body := f.serve(get(path)).Body.String()
		if !strings.Contains(body, `class="title read" href="/articles/`+articleID) {
			t.Fatalf("%s: the opened Article is not marked read:\n%s", path, body)
		}
		if strings.Contains(body, `class="title read" href="/articles/b"`) {
			t.Fatalf("%s: an unopened Article is marked read", path)
		}
	}
	if body := f.serve(get("/e/2026-12-02")).Body.String(); !strings.Contains(body, `class="title read" href="/e/2026-12-02/s/summit"`) {
		t.Fatalf("the opened Story is not marked read:\n%s", body)
	}
}

func TestTheServiceWorkerKeepsVisitedPastEditionsForOfflineReading(t *testing.T) {
	body := newFixture().serve(get("/sw.js")).Body.String()
	for _, want := range []string{`url.pathname === "/editions"`, `url.pathname.startsWith("/e/")`} {
		if !strings.Contains(body, want) {
			t.Fatalf("the worker does not cache %s", want)
		}
	}
	// Every page's header changed with past Editions (#258): pages cached
	// under the old version must not be served next to the new ones.
	if strings.Contains(body, `"agregado-v1"`) {
		t.Fatal("the worker's cache version was not bumped")
	}
	if strings.Contains(body, `"/search"`) {
		t.Fatal("the worker caches search results")
	}
	// app.css and app.js change with each release: a cache-first worker kept
	// an installed app on the old ones.
	if strings.Contains(body, `caches.match(request).then((hit) => hit ||`) {
		t.Fatal("the worker serves static files from its cache before the network")
	}
}
