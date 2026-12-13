package pwa

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/search"
)

type fakeSearch struct {
	queries []string
	results search.Results
}

func (f *fakeSearch) Search(_ context.Context, q string) (search.Results, error) {
	f.queries = append(f.queries, q)
	r := f.results
	r.Query = q
	return r, nil
}

func searchHits() []search.Hit {
	day := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	return []search.Hit{
		{Kind: search.KindStory, ID: "summit", Date: day, Title: "Leaders <meet>", Lede: "Leaders met in Lisbon."},
		{Kind: search.KindArticle, ID: articleID, Date: day.AddDate(0, 0, -1), Title: "Alpha rises",
			Summary: `{"kind":"news","claims":["Alpha claim one.","Alpha claim two."]}`},
	}
}

func TestSearchListsPastStoriesAndArticlesLinkingToTheirEditionPages(t *testing.T) {
	f := newFixture()
	f.search = &fakeSearch{results: search.Results{Hits: searchHits(), Semantic: true}}
	w := f.serve(get("/search?q=the+lisbon+summit"))
	body := w.Body.String()
	if w.Code != http.StatusOK || len(f.search.queries) != 1 || f.search.queries[0] != "the lisbon summit" {
		t.Fatalf("status %d, queries %q", w.Code, f.search.queries)
	}
	order := []string{
		`value="the lisbon summit"`,
		// Each result's date line comes before its title, as an item's does.
		"December 2, 2026", `href="/e/2026-12-02/s/summit"`, "Leaders &lt;meet&gt;", "Leaders met in Lisbon.",
		"December 1, 2026", `href="/e/2026-12-01#item-` + articleID + `"`, "Alpha rises", "Alpha claim one.",
	}
	at := -1
	for _, want := range order {
		i := strings.Index(body, want)
		if i <= at {
			t.Fatalf("search page: want %q after the previous of %v:\n%s", want, order, body)
		}
		at = i
	}
	if strings.Contains(body, "Alpha claim two.") {
		t.Fatal("a result shows more than one claim")
	}
	if strings.Contains(body, "keyword only") {
		t.Fatal("a semantic search says keyword only")
	}
}

func TestSearchResultsShowReadState(t *testing.T) {
	f := newFixture()
	f.search = &fakeSearch{results: search.Results{Hits: searchHits(), Semantic: true}}
	f.read = fakeReadState{"summit": true}
	body := f.serve(get("/search?q=summit")).Body.String()
	if !strings.Contains(body, `class="title read" href="/e/2026-12-02/s/summit"`) || strings.Contains(body, `class="title read" href="/articles/`) {
		t.Fatalf("read state:\n%s", body)
	}
}

func TestAnEmptySearchShowsOnlyTheForm(t *testing.T) {
	f := newFixture()
	f.search = &fakeSearch{}
	body := f.serve(get("/search")).Body.String()
	if len(f.search.queries) != 0 || !strings.Contains(body, `name="q"`) || strings.Contains(body, "Nothing found") {
		t.Fatalf("queries %q:\n%s", f.search.queries, body)
	}
}

func TestASearchWithNoHitsSaysSoAndAKeywordOnlySearchSaysThat(t *testing.T) {
	f := newFixture()
	f.search = &fakeSearch{}
	body := f.serve(get("/search?q=nothing")).Body.String()
	if !strings.Contains(body, "Nothing found") || !strings.Contains(body, "keyword only") {
		t.Fatalf("no hits:\n%s", body)
	}
}

func TestSearchingRecordsNoOpen(t *testing.T) {
	f := newFixture()
	f.search = &fakeSearch{results: search.Results{Hits: searchHits(), Semantic: true}}
	f.serve(get("/search?q=summit"))
	if len(f.opens.opened) != 0 || len(f.stories.opened) != 0 {
		t.Fatal("a search recorded an Open")
	}
}
