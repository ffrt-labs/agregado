package pwa

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/happenings"
)

type fakeHappenings []happenings.Happening

func (f fakeHappenings) ComingUp(context.Context) ([]happenings.Happening, error) { return f, nil }

func TestComingUpListsHappeningsInOrderLinkingToTheirPages(t *testing.T) {
	day := func(m time.Month, d, y int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	f := newFixture()
	f.happenings = fakeHappenings{
		{Title: "Lantern garden", When: happenings.When{Start: day(12, 18, 2026), End: day(1, 3, 2027)}},
		{Title: "Two nights", When: happenings.When{Start: day(12, 18, 2026), End: day(12, 20, 2026), Days: []time.Time{day(12, 18, 2026), day(12, 20, 2026)}}},
		{Title: "Organ <music>", Description: "Baroque by candlelight.", Venue: "Lindenkirche", District: "Friedenau", URL: "https://lindenkirche.example/orgel",
			When: happenings.When{Start: day(12, 20, 2026), End: day(12, 20, 2026), Days: []time.Time{day(12, 20, 2026)}}, Time: "16:00"},
		{Title: "Flea market", Announced: happenings.Announcement{DateText: "Sa, 20.12."}},
	}
	w := f.serve(get("/coming-up"))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, body)
	}
	at := 0
	for _, want := range []string{
		"Friday, December 18, 2026 to Sunday, January 3, 2027", "Lantern garden",
		"Friday, December 18, 2026 and Sunday, December 20, 2026", "Two nights",
		"Sunday, December 20, 2026", "16:00", "Lindenkirche", "Friedenau",
		`href="https://lindenkirche.example/orgel"`, "Organ &lt;music&gt;", "Baroque by candlelight.",
		"Date unclear", "Sa, 20.12.", "Flea market",
	} {
		i := strings.Index(body[at:], want)
		if i < 0 {
			t.Fatalf("page has no %q after byte %d:\n%s", want, at, body)
		}
		at += i + len(want)
	}
	// Opening one is not an Open: the link goes straight to the organiser.
	if len(f.opens.opened) != 0 || strings.Contains(body, "/articles/") || strings.Contains(body, `name="vote"`) {
		t.Errorf("the page records an Open or offers a Vote:\n%s", body)
	}
}

func TestComingUpWithNothingStoredSaysSo(t *testing.T) {
	if body := newFixture().serve(get("/coming-up")).Body.String(); !strings.Contains(body, "Nothing coming up yet.") {
		t.Errorf("page = %s", body)
	}
}
