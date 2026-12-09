package pwa

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

type fakeWriteUps map[string]writeups.WriteUp // by date + "/" + story id

func (f fakeWriteUps) WriteUp(_ context.Context, day time.Time, id string) (writeups.WriteUp, bool, error) {
	w, ok := f[day.Format("2006-01-02")+"/"+id]
	return w, ok, nil
}

func (f fakeWriteUps) LatestWriteUp(_ context.Context, id string) (writeups.WriteUp, time.Time, bool, error) {
	var latest string
	for key := range f {
		if strings.HasSuffix(key, "/"+id) && key > latest {
			latest = key
		}
	}
	if latest == "" {
		return writeups.WriteUp{}, time.Time{}, false, nil
	}
	day, _ := time.Parse("2006-01-02", strings.SplitN(latest, "/", 2)[0])
	return f[latest], day, true, nil
}

type fakeSections struct{ sections []string }

func (f *fakeSections) WriteUpSections(context.Context) ([]string, error) {
	if f.sections == nil {
		return writeups.DefaultSections, nil
	}
	return f.sections, nil
}
func (f *fakeSections) SetWriteUpSections(_ context.Context, s []string) error {
	f.sections = s
	return nil
}

// heatingWriteUp is the Write-up of the fixture Story (a1 DW, a2 NYT) for
// the Edition of 2026-12-09, written before a3 joined it.
func heatingWriteUp(lede string) writeups.WriteUp {
	return writeups.WriteUp{
		StoryID: storyID,
		Summary: [][]writeups.Claim{
			{{Text: lede, Cites: []string{"a2"}}, {Text: "Heat pumps become the default.", Cites: []string{"a1", "a2"}}},
			{{Text: "The opposition voted against it.", Cites: []string{"a2"}}},
		},
		Highlights: []writeups.Highlight{{Title: "The vote", Text: "395 to 270.", Cites: []string{"a2"}}},
		Timeline: []writeups.Event{
			{Date: "2026-11-01", Text: "The bill is tabled.", Cites: []string{"a1"}},
			{Date: "2026-12-08", Text: "It passes.", Cites: []string{"a2"}},
		},
		Images: []writeups.Image{{URL: "https://nyt.com/img.jpg", Alt: "The Bundestag", ArticleID: "a2", Credit: "The New York Times"}},
		Sources: []writeups.Source{
			{ArticleID: "a1", SourceTitle: "Deutsche Welle", Title: "Bundestag beschließt Heizungsgesetz", CanonicalURL: "https://www.dw.com/a"},
			{ArticleID: "a2", SourceTitle: "The New York Times", Title: "German parliament passes heating law", CanonicalURL: "https://www.nytimes.com/b"},
		},
	}
}

const editionPage = "/e/2026-12-09/s/" + storyID

func withWriteUps(f *fixture) *fixture {
	f.writeUps["2026-12-09/"+storyID] = heatingWriteUp("The Bundestag passed the heating law.")
	f.writeUps["2026-12-10/"+storyID] = heatingWriteUp("A day later, the Bundesrat approved it.")
	return f
}

func TestTheEditionsStoryPageShowsTheWriteUpTheEmailQuoted(t *testing.T) {
	f := withWriteUps(newFixture())
	w := f.serve(get(editionPage))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if !strings.Contains(body, "The Bundestag passed the heating law.") || strings.Contains(body, "the Bundesrat approved it") {
		t.Fatalf("the page does not show the 2026-12-09 Write-up:\n%s", body)
	}
	if !f.stories.opened[storyID] {
		t.Error("viewing the Edition's Story page is the Story's Open")
	}
}

func TestCitationsAreNumberedPerStoryAndOpenTheArticle(t *testing.T) {
	body := withWriteUps(newFixture()).serve(get(editionPage)).Body.String()
	// a2 is cited first, so it is [1]; a1 is [2].
	for _, want := range []string{
		`The Bundestag passed the heating law.<a class="cite" href="/articles/a2"`,
		`>[1]</a>`,
		`Heat pumps become the default.<a class="cite" href="/articles/a1"`,
		`<a class="cite" href="/articles/a1" title="Deutsche Welle: Bundestag beschließt Heizungsgesetz">[2]</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q:\n%s", want, body)
		}
	}
}

func TestNoSectionIsRenderedEmpty(t *testing.T) {
	body := withWriteUps(newFixture()).serve(get(editionPage)).Body.String()
	for _, filled := range []string{">Summary</h2>", ">Highlights</h2>", ">Timeline</h2>", ">Images</h2>", ">Sources</h2>"} {
		if !strings.Contains(body, filled) {
			t.Errorf("filled section %q missing", filled)
		}
	}
	for _, empty := range []string{">Quote</h2>", ">Perspectives</h2>"} {
		if strings.Contains(body, empty) {
			t.Errorf("empty section %q rendered", empty)
		}
	}
	if !strings.Contains(body, `src="https://nyt.com/img.jpg"`) || !strings.Contains(body, "The New York Times") {
		t.Error("the image is not shown credited to its Source")
	}
}

func TestTheStoryPageShowsTheSectionsTheSettingsChose(t *testing.T) {
	f := withWriteUps(newFixture())
	f.sections.sections = []string{writeups.SectionTimeline, writeups.SectionSummary}
	body := f.serve(get(editionPage)).Body.String()
	timeline, summary := strings.Index(body, ">Timeline</h2>"), strings.Index(body, ">Summary</h2>")
	if timeline < 0 || summary < 0 || timeline > summary {
		t.Fatalf("want Timeline then Summary:\n%s", body)
	}
	if strings.Contains(body, ">Highlights</h2>") || strings.Contains(body, ">Sources</h2>") {
		t.Error("a hidden section is shown")
	}
}

func TestTheWriteUpShowsTheStoryAsItWasForTheEdition(t *testing.T) {
	// The fixture Story now also has a3, which joined after the build.
	body := withWriteUps(newFixture()).serve(get(editionPage)).Body.String()
	if strings.Contains(body, "Was das Gesetz bedeutet") {
		t.Error("an Article that joined the Story after the Edition is shown")
	}
	if !strings.Contains(body, "<h1>German parliament passes heating law</h1>") {
		t.Errorf("headline missing:\n%s", body)
	}
}

func TestAStoryWithoutAWriteUpKeepsItsArticlesPage(t *testing.T) {
	body := newFixture().serve(get(editionPage)).Body.String()
	if !strings.Contains(body, "<h1>German parliament passes heating law</h1>") || !strings.Contains(body, "The Bundestag passed the law.") {
		t.Fatalf("fallback page missing the headline's claims:\n%s", body)
	}
}

func TestTheEditionsVoteLinkLandsOnTheEditionsPage(t *testing.T) {
	f := withWriteUps(newFixture())
	w := f.serve(get(editionPage + "/vote/up"))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != editionPage+"?voted=up" || f.stories.votes[storyID] != "up" {
		t.Fatalf("status %d, location %q, vote %q", w.Code, w.Header().Get("Location"), f.stories.votes[storyID])
	}
	f.stories.opened = map[string]bool{}
	f.serve(get(editionPage + "?voted=up"))
	if f.stories.opened[storyID] {
		t.Error("landing after an email vote is not an Open")
	}
	w = f.serve(post(editionPage+"/vote", url.Values{"vote": {"down"}}))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != editionPage || f.stories.votes[storyID] != "down" {
		t.Fatalf("page vote: status %d, location %q", w.Code, w.Header().Get("Location"))
	}
}

func TestABadEditionDateIsNotFound(t *testing.T) {
	if w := newFixture().serve(get("/e/yesterday/s/" + storyID)); w.Code != http.StatusNotFound {
		t.Fatalf("status %d", w.Code)
	}
}

func TestTheUndatedStoryPageShowsTheLatestWriteUp(t *testing.T) {
	body := withWriteUps(newFixture()).serve(get("/stories/" + storyID)).Body.String()
	if !strings.Contains(body, "the Bundesrat approved it") {
		t.Fatalf("want the newest Write-up:\n%s", body)
	}
}

func TestTheEditionLinksAStoryToItsWriteUpAndShowsItsLede(t *testing.T) {
	f := newFixture()
	f.editions.found = true
	f.editions.artifact = digestartifact.Artifact{Date: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), SelectedCount: 1, CandidateCount: 3,
		Items: []digestartifact.Item{{Lede: "The Bundestag passed the heating law.", Candidate: digestartifact.Candidate{Article: digestartifact.Article{
			ID: storyID, Kind: digestartifact.KindStory, Title: "German parliament passes heating law", Coverage: 2,
			Summary: `{"kind":"news","claims":["A headline claim."]}`}}}}}
	body := f.serve(get("/")).Body.String()
	if !strings.Contains(body, `href="`+editionPage+`"`) || !strings.Contains(body, "The Bundestag passed the heating law.") || strings.Contains(body, "A headline claim.") {
		t.Errorf("Edition item:\n%s", body)
	}
}

func TestSettingsChooseTheWriteUpSectionsAndTheirOrder(t *testing.T) {
	f := newFixture()
	body := f.serve(get("/settings")).Body.String()
	if !strings.Contains(body, `name="show_timeline"`) || !strings.Contains(body, `name="order_timeline"`) {
		t.Fatalf("Settings miss the Write-up sections:\n%s", body)
	}
	w := f.serve(post("/settings/writeups", url.Values{
		"show_summary": {"on"}, "order_summary": {"2"},
		"show_timeline": {"on"}, "order_timeline": {"1"},
		"order_highlights": {"3"},
	}))
	want := []string{writeups.SectionTimeline, writeups.SectionSummary}
	if w.Code != http.StatusSeeOther || strings.Join(f.sections.sections, ",") != strings.Join(want, ",") {
		t.Fatalf("status %d, sections %v, want %v", w.Code, f.sections.sections, want)
	}
	if w := f.serve(post("/settings/writeups", url.Values{})); w.Code != http.StatusBadRequest {
		t.Fatalf("hiding every section: status %d, want 400", w.Code)
	}
}
