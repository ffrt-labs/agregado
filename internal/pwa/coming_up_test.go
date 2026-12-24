package pwa

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/happenings"
)

type fakeHappenings []happenings.Listed

func (f fakeHappenings) Stored(context.Context) ([]happenings.Listed, error) { return f, nil }

// on is the When of a dated Happening's days, "2006-01-02".
func on(days ...string) happenings.When {
	var w happenings.When
	for _, s := range days {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			panic(err)
		}
		w.Days = append(w.Days, d)
	}
	w.Start, w.End = w.Days[0], w.Days[len(w.Days)-1]
	return w
}

func run(from, until string) happenings.When {
	w := on(from, until)
	w.Days = nil
	return w
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// inOrder fails unless the page's text has each of want, in this order.
func inOrder(t *testing.T, body string, want ...string) {
	t.Helper()
	text := strings.Join(strings.Fields(tagRe.ReplaceAllString(body[strings.Index(body, "<main"):], " ")), " ")
	at := 0
	for _, w := range want {
		i := strings.Index(text[at:], w)
		if i < 0 {
			t.Fatalf("page has no %q after %q:\n%s", w, text[:at], text[at:])
		}
		at += i + len(w)
	}
}

// A run whose issue gives no end says so, and shows no date as its end.
func TestARunWithNoEndGivenSaysSo(t *testing.T) {
	f := comingUpFixture()
	going, opening := run("2026-11-05", "2026-12-20"), run("2026-12-21", "2026-12-27")
	going.NoEnd, opening.NoEnd = true, true
	f.happenings = append(fakeHappenings{
		{Happening: happenings.Happening{Title: "Toy museum", When: going}},
		{Happening: happenings.Happening{Title: "Curling", When: opening}},
	}, f.happenings...)
	body := f.serve(get("/coming-up")).Body.String()
	inOrder(t, body, "Monday, December 21", "No end date given", "Curling", "Mon, Dec 21 to Wed, Dec 30", "Ice rink",
		"Still running", "Until Sun, Jan 3, 2027", "Lantern garden", "No end date given", "Toy museum", "Date unclear")
	for _, invented := range []string{"Dec 27<", "Until Sun, Dec 20"} {
		if strings.Contains(body[strings.Index(body, "Still running"):], invented) {
			t.Errorf("the page has the invented end %q", invented)
		}
	}
}

func comingUpFixture() *fixture {
	f := newFixture()
	f.now = time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	unclear := happenings.Listed{Happening: happenings.Happening{Title: "Flea market", Announced: happenings.Announcement{
		DateText: "Sa, 26.12.", Period: happenings.Period{Start: on("2026-12-18").Start, End: on("2026-12-20").Start}}}, Sources: []string{"visitBerlin"}}
	f.happenings = fakeHappenings{
		{Happening: happenings.Happening{Title: "Lantern garden", When: run("2026-11-18", "2027-01-03")}, Sources: []string{"visitBerlin"}},
		{Happening: happenings.Happening{Title: "Ice rink", When: run("2026-12-21", "2026-12-30")}, Sources: []string{"visitBerlin"}},
		{Happening: happenings.Happening{Title: "Three nights", When: on("2026-12-18", "2026-12-19", "2026-12-20"), Time: "19:30"}, Sources: []string{"visitBerlin"}},
		{Happening: happenings.Happening{Title: "Two Sundays", When: on("2026-12-20", "2026-12-27")}, Sources: []string{"visitBerlin"}},
		{Happening: happenings.Happening{Title: "Organ <music>", Description: "Baroque by candlelight.", Venue: "Lindenkirche", District: "Friedenau",
			URL: "https://lindenkirche.example/orgel", When: on("2026-12-20"), Time: "16:00"}, Sources: []string{"visitBerlin", "Rausgegangen"}},
		unclear,
	}
	return f
}

func TestComingUpShowsDaysThenRunsThenDateUnclear(t *testing.T) {
	f := comingUpFixture()
	w := f.serve(get("/coming-up"))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, body)
	}
	inOrder(t, body,
		"Coming Up",
		"Saturday, December 19", "Fri, Dec 18 to Sun, Dec 20", "19:30", "Three nights",
		"Sunday, December 20", "Sun, Dec 20 and Sun, Dec 27", "Two Sundays",
		"16:00", "Lindenkirche", "Friedenau", "Organ &lt;music&gt;", "Baroque by candlelight.", "Announced by visitBerlin, Rausgegangen",
		"Monday, December 21", "Mon, Dec 21 to Wed, Dec 30", "Ice rink",
		"Still running", "Until Sun, Jan 3, 2027", "Lantern garden",
		"Date unclear", "“Sa, 26.12.”", "Flea market",
	)
	for _, title := range []string{"Three nights", "Lantern garden", "Ice rink", "Two Sundays"} {
		if n := strings.Count(body, title); n != 1 {
			t.Errorf("%q is on the page %d times, want once", title, n)
		}
	}
}

// The page is as of now: what ended goes with nothing having run, and stays
// stored.
func TestAHappeningThatIsOverLeavesThePageOnItsOwn(t *testing.T) {
	f := comingUpFixture()
	f.now = time.Date(2026, 12, 20, 23, 0, 0, 0, time.UTC) // Monday in Berlin
	body := f.serve(get("/coming-up")).Body.String()
	for _, gone := range []string{"Three nights", "Organ", "Flea market", "Date unclear"} {
		if strings.Contains(body, gone) {
			t.Errorf("the page still has %q:\n%s", gone, body)
		}
	}
	inOrder(t, body, "Sunday, December 27", "Two Sundays", "Still running", "Ice rink", "Lantern garden")

	f.now = time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	if body := f.serve(get("/coming-up")).Body.String(); !strings.Contains(body, "Nothing coming up") {
		t.Errorf("with everything over, the page is\n%s", body)
	}
}

// Opening a Happening leaves Agregado for the organiser's page: no Open, no
// Vote, so nothing PREFERENCES.md is regenerated from.
func TestAHappeningLinksStraightToItsOwnPage(t *testing.T) {
	f := comingUpFixture()
	body := f.serve(get("/coming-up")).Body.String()
	if !strings.Contains(body, `href="https://lindenkirche.example/orgel" rel="noreferrer">Organ &lt;music&gt;</a>`) {
		t.Errorf("the title does not link to the organiser's page:\n%s", body)
	}
	main := body[strings.Index(body, "<main"):strings.Index(body, "</main>")]
	for _, tracked := range []string{`href="/r/`, `href="/f/`, `href="/articles/`, `name="vote"`, "data-article"} {
		if strings.Contains(main, tracked) {
			t.Errorf("the page has %s:\n%s", tracked, main)
		}
	}
	if len(f.opens.opened) != 0 || len(f.votes) != 0 || len(f.scores.events) != 0 {
		t.Errorf("recorded opens %v, votes %v, events %v", f.opens.opened, f.votes, f.scores.events)
	}
}

func TestComingUpWithNothingStoredSaysSo(t *testing.T) {
	body := newFixture().serve(get("/coming-up")).Body.String()
	inOrder(t, body, "Coming Up", "Nothing coming up", "Settings")
	if strings.Contains(body, "Still running") || strings.Contains(body, "Date unclear") {
		t.Errorf("an empty page has group headings:\n%s", body)
	}
}

const comingUpTab = `<a href="/coming-up">Coming Up</a>`

// The tab is today's page's, right after All, where a phone shows it without
// scrolling the row; the Edition itself, stored or browsed later, never has it.
func TestTheComingUpTabIsOnTodaysEditionOnly(t *testing.T) {
	f := newFixture()
	artifact := edition()
	f.editions.artifact, f.editions.found, f.editions.past = artifact, true, []digestartifact.Artifact{artifact}
	before, _ := json.Marshal(artifact)

	body := f.serve(get("/")).Body.String()
	tabs := body[strings.Index(body, `<nav class="tabs"`):]
	tabs = tabs[:strings.Index(tabs, "</nav>")]
	if !strings.Contains(tabs, `<a href="#all">All</a>`+comingUpTab) || !strings.Contains(tabs, `href="#tag-economy"`) {
		t.Errorf("tabs = %s, want Coming Up right after All", tabs)
	}
	if past := f.serve(get("/e/2026-12-09")).Body.String(); strings.Contains(past, "/coming-up") {
		t.Errorf("a past Edition shows the tab:\n%s", past)
	}
	if after, _ := json.Marshal(f.editions.artifact); string(after) != string(before) {
		t.Errorf("the Edition changed:\n%s\n%s", before, after)
	}

	// An Edition whose items carry no tag still links to it.
	for i := range artifact.Items {
		artifact.Items[i].Topics = nil
	}
	if body := f.serve(get("/")).Body.String(); !strings.Contains(body, comingUpTab) {
		t.Errorf("an untagged Edition has no Coming Up tab:\n%s", body)
	}
}
