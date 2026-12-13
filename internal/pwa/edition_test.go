package pwa

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
)

func edition() digestartifact.Artifact {
	item := func(id, title, url, summary string, score int, explore bool) digestartifact.Item {
		return digestartifact.Item{Candidate: digestartifact.Candidate{Exploration: explore, Article: digestartifact.Article{
			ID: id, Title: title, CanonicalURL: url, Summary: summary, Score: score, Topics: []string{"economy"},
		}}}
	}
	return digestartifact.Artifact{
		Date: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), SelectedCount: 2, CandidateCount: 7,
		Items: []digestartifact.Item{
			item(articleID, "Alpha <rises>", "https://www.alpha.example/story", `{"kind":"news","claims":["Alpha claim one.","Alpha claim two.","Alpha claim three."]}`, 5, false),
			item("b", "Beta", "https://beta.example/x", "", 2, true),
		},
	}
}

func TestTheEditionListsTheLatestDigestsItemsLinkingToTheirArticlePages(t *testing.T) {
	f := newFixture()
	f.editions.artifact, f.editions.found = edition(), true
	w := f.serve(get("/"))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	for _, want := range []string{
		`href="/articles/` + articleID + `" data-article`,
		"Alpha &lt;rises&gt;",
		"alpha.example",
		"Alpha claim one.", "Alpha claim two.",
		`href="/articles/b" data-article`,
		"December 9, 2026",
		`rel="manifest" href="/manifest.webmanifest"`,
		`src="/static/app.js"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("Edition misses %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Alpha claim three.") {
		t.Fatal("Edition shows more than two claims")
	}
	if len(f.opens.opened) != 0 {
		t.Fatal("viewing the Edition recorded an Open")
	}
}

func TestTheEditionShowsHeadlinesThenForYou(t *testing.T) {
	f := newFixture()
	artifact := edition()
	headline := digestartifact.Item{Candidate: digestartifact.Candidate{Article: digestartifact.Article{
		ID: "summit", Kind: digestartifact.KindStory, Title: "Leaders meet", Coverage: 4, Score: 4, Topics: []string{"politics"},
	}}, Section: digestartifact.SectionHeadlines, MatchesInterests: true}
	artifact.Items = append([]digestartifact.Item{headline}, artifact.Items...)
	f.editions.artifact, f.editions.found = artifact, true
	// The All tab, shown by default, holds the sections in order.
	body := section(t, f.serve(get("/")).Body.String(), `id="all"`)
	// As in the email, an item's line and flags come before its title.
	order := []string{"Headlines", "Matches your interests", `href="/e/2026-12-09/s/summit"`, "For you", `href="/articles/` + articleID + `"`}
	at := -1
	for _, want := range order {
		i := strings.Index(body, want)
		if i <= at {
			t.Fatalf("Edition: want %q after the previous of %v:\n%s", want, order, body)
		}
		at = i
	}
}

// #251: the Edition has a tab per tag. The tabs are sections of the one
// page, switched by their #fragment, so they need no request and read
// offline from the cached Edition.
func TestTheEditionHasATabPerTagOnTheSamePage(t *testing.T) {
	f := newFixture()
	artifact := edition()
	headline := digestartifact.Item{Candidate: digestartifact.Candidate{Article: digestartifact.Article{
		ID: "summit", Kind: digestartifact.KindStory, Title: "Leaders meet", Coverage: 4, Score: 4, Topics: []string{"politics"},
	}}, Section: digestartifact.SectionHeadlines}
	artifact.Items = append([]digestartifact.Item{headline}, artifact.Items...)
	f.editions.artifact, f.editions.found = artifact, true
	body := f.serve(get("/")).Body.String()
	for _, want := range []string{`href="#tag-economy"`, `href="#tag-politics"`, `id="tag-economy"`, `id="tag-politics"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("Edition misses %q:\n%s", want, body)
		}
	}
	// economy is the commoner tag, so its tab comes first.
	if strings.Index(body, `href="#tag-economy"`) > strings.Index(body, `href="#tag-politics"`) {
		t.Errorf("tabs not ordered by how many items carry the tag:\n%s", body)
	}
	politics := section(t, body, `id="tag-politics"`)
	if !strings.Contains(politics, "Leaders meet") || strings.Contains(politics, "Beta") {
		t.Errorf("the politics tab holds the wrong items:\n%s", politics)
	}
	economy := section(t, body, `id="tag-economy"`)
	if !strings.Contains(economy, "Beta") || !strings.Contains(economy, "Alpha &lt;rises&gt;") || strings.Contains(economy, "Leaders meet") {
		t.Errorf("the economy tab holds the wrong items:\n%s", economy)
	}
}

// A search hit links to an Article's item on its Edition page (#258).
func TestEachItemOfTheEditionIsAnAnchorOnce(t *testing.T) {
	f := newFixture()
	f.editions.past = []digestartifact.Artifact{edition()}
	body := f.serve(get("/e/2026-12-09")).Body.String()
	if n := strings.Count(body, `id="item-b"`); n != 1 {
		t.Fatalf("item anchor appears %d times, want once (not again in its tag tab):\n%s", n, body)
	}
	if !strings.Contains(section(t, body, `id="all"`), `id="item-b"`) {
		t.Fatal("the anchor is not in the All tab, which an anchor link shows")
	}
}

// section is the <section> of body that opens with attr.
func section(t *testing.T, body, attr string) string {
	t.Helper()
	i := strings.Index(body, attr)
	if i < 0 {
		t.Fatalf("no section with %s", attr)
	}
	end := strings.Index(body[i:], "</section>")
	if end < 0 {
		t.Fatalf("section %s is not closed", attr)
	}
	return body[i : i+end]
}

func TestAnEditionWithoutHeadlinesShowsNoHeadlinesHeading(t *testing.T) {
	f := newFixture()
	f.editions.artifact, f.editions.found = edition(), true
	if body := f.serve(get("/")).Body.String(); strings.Contains(body, "Headlines") {
		t.Fatalf("an Edition without Headlines shows the heading:\n%s", body)
	}
}

func TestBeforeAnyDigestTheEditionSaysSo(t *testing.T) {
	w := newFixture().serve(get("/"))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "No Edition yet") {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
}
