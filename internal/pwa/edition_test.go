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
	body := f.serve(get("/")).Body.String()
	order := []string{"Headlines", `href="/e/2026-12-09/s/summit"`, "Matches your interests", "For you", `href="/articles/` + articleID + `"`}
	at := -1
	for _, want := range order {
		i := strings.Index(body, want)
		if i <= at {
			t.Fatalf("Edition: want %q after the previous of %v:\n%s", want, order, body)
		}
		at = i
	}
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
