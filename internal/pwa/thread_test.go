package pwa

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// fakeThreads holds each Story's Thread, newest first; Thread keeps the
// entries dated before the page's Edition.
type fakeThreads map[string][]writeups.Previous

func (f fakeThreads) Thread(_ context.Context, id string, before time.Time) ([]writeups.Previous, error) {
	var out []writeups.Previous
	for _, p := range f[id] {
		if before.IsZero() || p.Date.Before(before) {
			out = append(out, p)
		}
	}
	return out, nil
}

func threadDay(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func earlier(id string, d int, lede string) writeups.Previous {
	return writeups.Previous{StoryID: id, Date: threadDay(d), WriteUp: writeups.WriteUp{StoryID: id,
		Summary: [][]writeups.Claim{{{Text: lede, Cites: []string{"x"}}}},
		Sources: []writeups.Source{{ArticleID: "x", Title: "Title of " + id}}}}
}

const (
	day8Story = "00000000-0000-4000-8000-000000000008"
	day7Story = "00000000-0000-4000-8000-000000000007"
)

func withThread(f *fixture) *fixture {
	f.threads[storyID] = []writeups.Previous{
		earlier(day8Story, 8, "The Bundestag debated the heating law."),
		earlier(day7Story, 7, "The coalition agreed on a heating law."),
	}
	return f
}

func TestAContinuationsPageLinksToThePreviousStorysEdition(t *testing.T) {
	body := withThread(withWriteUps(newFixture())).serve(get(editionPage)).Body.String()
	update := `href="` + digestartifact.EditionStoryPath(threadDay(8), day8Story) + `"`
	at := strings.Index(body, "Update to:")
	if at < 0 || !strings.Contains(body[at:], update) {
		t.Fatalf("page lacks Update to: linking %s:\n%s", update, body)
	}
}

func TestTheStorySoFarListsTheThreadNewestFirst(t *testing.T) {
	body := withThread(withWriteUps(newFixture())).serve(get(editionPage)).Body.String()
	at := strings.Index(body, "The story so far")
	if at < 0 {
		t.Fatalf("page lacks The story so far:\n%s", body)
	}
	rest := body[at:]
	day8 := strings.Index(rest, `href="/e/2026-12-08/s/`+day8Story+`"`)
	day7 := strings.Index(rest, `href="/e/2026-12-07/s/`+day7Story+`"`)
	if day8 < 0 || day7 < 0 || day8 > day7 {
		t.Fatalf("thread links missing or out of order (day 8 at %d, day 7 at %d):\n%s", day8, day7, rest)
	}
	for _, s := range []string{"The Bundestag debated the heating law.", "The coalition agreed on a heating law.", "December 8, 2026"} {
		if !strings.Contains(rest, s) {
			t.Errorf("The story so far lacks %q", s)
		}
	}
}

func TestAnEditionsPageShowsOnlyTheThreadBeforeIt(t *testing.T) {
	f := withThread(withWriteUps(newFixture()))
	f.threads[storyID] = append([]writeups.Previous{earlier("later", 10, "Too late.")}, f.threads[storyID]...)
	body := f.serve(get(editionPage)).Body.String()
	if strings.Contains(body, "Too late.") {
		t.Error("the 2026-12-09 page shows a Write-up of a later Edition")
	}
}

func TestAStoryOfItsOwnHasNoThreadOnItsPage(t *testing.T) {
	body := withWriteUps(newFixture()).serve(get(editionPage)).Body.String()
	if strings.Contains(body, "Update to:") || strings.Contains(body, "The story so far") {
		t.Errorf("a Story in no Thread shows one:\n%s", body)
	}
}

func TestTheEditionMarksAContinuation(t *testing.T) {
	f := newFixture()
	f.editions.artifact = digestartifact.Artifact{Date: threadDay(9), SelectedCount: 1, Items: []digestartifact.Item{{
		UpdateURL: "https://agregado.example" + digestartifact.EditionStoryPath(threadDay(8), day8Story),
		Candidate: digestartifact.Candidate{Article: digestartifact.Article{ID: storyID, Kind: digestartifact.KindStory, Title: "Heating law", Coverage: 2}}}}}
	f.editions.found = true
	body := f.serve(get("/")).Body.String()
	if !strings.Contains(body, "Update to") || !strings.Contains(body, `href="/e/2026-12-08/s/`+day8Story+`"`) {
		t.Errorf("the Edition does not mark the continuation:\n%s", body)
	}
}

func TestTheEditionMarksAStorySeenBefore(t *testing.T) {
	f := newFixture()
	seen := threadDay(8)
	f.editions.artifact = digestartifact.Artifact{Date: threadDay(9), SelectedCount: 1, Items: []digestartifact.Item{{
		SeenOn: &seen, SeenURL: "https://agregado.example" + digestartifact.EditionStoryPath(seen, storyID),
		Candidate: digestartifact.Candidate{Article: digestartifact.Article{ID: storyID, Kind: digestartifact.KindStory, Title: "Heating law", Coverage: 2}}}}}
	f.editions.found = true
	body := f.serve(get("/")).Body.String()
	if !strings.Contains(body, "Seen before") || !strings.Contains(body, `href="/e/2026-12-08/s/`+storyID+`"`) {
		t.Errorf("the Edition does not mark the returning Story:\n%s", body)
	}
}
