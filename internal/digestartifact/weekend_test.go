package digestartifact

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/happenings"
)

// fakeListings is the stored Happenings and the weekend block's day.
type fakeListings struct {
	stored         []happenings.Listed
	day            time.Weekday
	err, dayErr    error
	happeningReads int
}

func (f *fakeListings) Stored(context.Context) ([]happenings.Listed, error) {
	f.happeningReads++
	return f.stored, f.err
}
func (f *fakeListings) WeekendDay(context.Context) (time.Weekday, error) { return f.day, f.dayErr }

// dec is a day of December 2026; the 18th is a Friday.
func dec(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func onDays(title, clock, venue string, days ...int) happenings.Listed {
	h := happenings.Happening{Title: title, Time: clock, Venue: venue}
	for _, d := range days {
		h.When.Days = append(h.When.Days, dec(d))
	}
	h.When.Start, h.When.End = h.When.Days[0], h.When.Days[len(days)-1]
	return happenings.Listed{Happening: h}
}

func aRun(title, venue string, from, until int) happenings.Listed {
	return happenings.Listed{Happening: happenings.Happening{Title: title, Venue: venue, When: happenings.When{Start: dec(from), End: dec(until)}}}
}

func weekendDigest(t *testing.T, listings *fakeListings, day time.Time) Artifact {
	t.Helper()
	a, created, err := weekendService(&memoryStore{articles: scoreArticles(), artifacts: map[string]Artifact{}}, listings).ForDate(context.Background(), day)
	if err != nil || !created {
		t.Fatalf("created = %v, err = %v, want a saved Digest", created, err)
	}
	return a
}

func weekendService(store Store, listings *fakeListings) *Service {
	return NewService(store, &fakeFrontier{}, "https://agregado.example/", 3, 10, WithWeekend(listings, listings))
}

const comingUpLink = "https://agregado.example/coming-up"

func hasWeekend(a Artifact) bool {
	return strings.Contains(a.HTML, comingUpLink) && strings.Contains(a.Text, comingUpLink)
}

func TestOnlyTheDigestOfTheSetDayHasTheWeekendBlock(t *testing.T) {
	// Something on every day, so only the day can leave the block out.
	stored := []happenings.Listed{onDays("Market", "", "", 18), onDays("Concert", "", "", 25)}
	for _, set := range []time.Weekday{time.Friday, time.Monday, time.Saturday, time.Sunday} {
		for d := 14; d <= 20; d++ {
			a := weekendDigest(t, &fakeListings{stored: stored, day: set}, dec(d))
			if want := dec(d).Weekday() == set; hasWeekend(a) != want {
				t.Errorf("set to %s, the Digest of %s: block = %v", set, dec(d).Weekday(), !want)
			}
		}
	}
}

// The date key names the Digest's day, at midnight UTC. In Berlin that
// instant is the same day, and the block reads it as that civil day.
func TestTheWeekendIsCountedFromTheDigestsOwnDay(t *testing.T) {
	stored := []happenings.Listed{onDays("This weekend", "", "", 20), onDays("Next weekend", "", "", 27)}
	for d, want := range map[int]string{18: "This weekend", 17: "This weekend", 19: "Next weekend", 20: "Next weekend"} {
		a := weekendDigest(t, &fakeListings{stored: stored, day: dec(d).Weekday()}, dec(d).Add(23*time.Hour))
		for _, title := range []string{"This weekend", "Next weekend"} {
			if strings.Contains(a.Text, title) != (title == want) {
				t.Errorf("the Digest of %s names the wrong weekend, want %q:\n%s", dec(d).Weekday(), want, a.Text)
			}
		}
	}
}

func TestTheWeekendBlockSaysWhatWhenAndWhere(t *testing.T) {
	linked := onDays("Punk & <Jazz>", "20:00", "SO36", 18)
	linked.URL = "https://so36.example/jazz"
	unclear := happenings.Listed{Happening: happenings.Happening{Title: "Some day", Announced: happenings.Announcement{Period: happenings.Period{Start: dec(18), End: dec(20)}}}}
	noEnd, noStart := aRun("Toys", "", 1, 20), aRun("Ending", "Ufer", 18, 20)
	noEnd.When.NoEnd, noStart.When.NoStart = true, true
	a := weekendDigest(t, &fakeListings{day: time.Friday, stored: []happenings.Listed{
		noEnd, noStart, aRun("Rink", "Eisstadion", 18, 31), unclear, linked, onDays("Fair", "11:00", "Arena", 18, 19, 20), onDays("Film", "", "", 17, 19, 20),
		aRun("Klimt", "Neue Nationalgalerie", 1, 20), aRun("Lights", "Zoo", 19, 31), aRun("Too long", "", 1, 21),
	}}, dec(18))

	seen := visible(a.HTML)
	at := -1
	for _, want := range []string{
		"The weekend Fri, Dec 18 to Sun, Dec 20",
		"Rink · Opens Fri · Eisstadion", "Fair · Fri to Sun, 11:00 · Arena", "Punk & <Jazz> · Fri, 20:00 · SO36",
		"Film · Sat and Sun", "Lights · Opens Sat · Zoo", "Ending · Until Sun, Dec 20 · Ufer", "Klimt · Until Sun, Dec 20 · Neue Nationalgalerie",
		"See everything in Coming Up",
	} {
		i := strings.Index(seen, want)
		if i <= at {
			t.Fatalf("html lacks %q in its place:\n%s", want, seen)
		}
		at = i
	}
	if !strings.Contains(a.HTML, `href="https://so36.example/jazz"`) {
		t.Error("a Happening does not link to its own page")
	}
	at = -1
	for _, want := range []string{
		"— The weekend · Fri, Dec 18 to Sun, Dec 20",
		"\n- Rink · Opens Fri · Eisstadion\n", "\n- Fair · Fri to Sun, 11:00 · Arena\n", "\n- Punk & <Jazz> · Fri, 20:00 · SO36\n",
		"\n- Film · Sat and Sun\n", "\n- Lights · Opens Sat · Zoo\n", "\n- Klimt · Until Sun, Dec 20 · Neue Nationalgalerie\n",
		"See everything in Coming Up: " + comingUpLink,
	} {
		i := strings.Index(a.Text, want)
		if i <= at {
			t.Fatalf("text lacks %q in its place:\n%s", want, a.Text)
		}
		at = i
	}
	for _, not := range []string{"Some day", "Too long", "Toys"} {
		if strings.Contains(a.HTML+a.Text, not) {
			t.Errorf("the block names %q", not)
		}
	}
}

func TestPastTenHappeningsTheBlockCountsTheRest(t *testing.T) {
	var stored []happenings.Listed
	for i := range 13 {
		stored = append(stored, onDays(fmt.Sprintf("Gig-%02d", i), "", "", 19))
	}
	a := weekendDigest(t, &fakeListings{day: time.Friday, stored: stored}, dec(18))
	for part, out := range map[string]string{"html": a.HTML, "text": a.Text} {
		if n := strings.Count(out, "Gig-"); n != 10 {
			t.Errorf("%s names %d, want 10", part, n)
		}
	}
	if !strings.Contains(visible(a.HTML), "and 3 more in Coming Up") || !strings.Contains(a.Text, "and 3 more in Coming Up: "+comingUpLink) {
		t.Errorf("the rest is not counted:\n%s", a.Text)
	}
}

func TestAWeekendWithNothingOnHasNoBlock(t *testing.T) {
	a := weekendDigest(t, &fakeListings{day: time.Friday, stored: []happenings.Listed{onDays("Later", "", "", 23)}}, dec(18))
	if plain := weekendDigest(t, &fakeListings{day: time.Monday}, dec(18)); a.HTML != plain.HTML || a.Text != plain.Text {
		t.Errorf("the Digest is not the plain one:\n%s", a.Text)
	}
}

func TestTheSameDigestKeepsItsWeekendBlock(t *testing.T) {
	store := &memoryStore{articles: scoreArticles(), artifacts: map[string]Artifact{}}
	listings := &fakeListings{day: time.Friday, stored: []happenings.Listed{onDays("Market", "", "", 19)}}
	service := weekendService(store, listings)
	first, _, err := service.ForDate(context.Background(), dec(18))
	if err != nil || !strings.Contains(first.Text, "Market") {
		t.Fatalf("err = %v, text:\n%s", err, first.Text)
	}
	listings.stored, listings.day = []happenings.Listed{onDays("Cancelled", "", "", 19)}, time.Monday
	again, created, err := service.ForDate(context.Background(), dec(18))
	if err != nil || created || again.HTML != first.HTML || again.Text != first.Text {
		t.Fatalf("created = %v, err = %v, text:\n%s", created, err, again.Text)
	}
}

func TestADigestSavedWithoutABlockGainsNone(t *testing.T) {
	old := Artifact{ID: "old", Date: dec(18), HTML: "<p>old</p>", Text: "old", SelectedCount: 1}
	store := &memoryStore{artifacts: map[string]Artifact{"2026-12-18": old}}
	listings := &fakeListings{day: time.Friday, stored: []happenings.Listed{onDays("Market", "", "", 19)}}
	got, created, err := weekendService(store, listings).ForDate(context.Background(), dec(18))
	if err != nil || created || !reflect.DeepEqual(got, old) || listings.happeningReads != 0 {
		t.Fatalf("got (%+v, %v, %v), want the stored artifact", got, created, err)
	}
}

func TestHappeningsAreNotDigestItems(t *testing.T) {
	with := weekendDigest(t, &fakeListings{day: time.Friday, stored: []happenings.Listed{onDays("Market", "", "", 19)}}, dec(18))
	without := weekendDigest(t, &fakeListings{day: time.Monday}, dec(18))
	if !reflect.DeepEqual(with.Items, without.Items) || with.SelectedCount != without.SelectedCount || with.CandidateCount != without.CandidateCount {
		t.Fatalf("items %+v (%d of %d), want %+v (%d of %d)", with.Items, with.SelectedCount, with.CandidateCount, without.Items, without.SelectedCount, without.CandidateCount)
	}
}

func TestTheWeekendBlockAloneMakesNoDigest(t *testing.T) {
	store := &memoryStore{artifacts: map[string]Artifact{}}
	a, created, err := weekendService(store, &fakeListings{day: time.Friday, stored: []happenings.Listed{onDays("Market", "", "", 19)}}).ForDate(context.Background(), dec(18))
	if err != nil || created || len(store.artifacts) != 0 || a.EmptyReason == "" || strings.Contains(a.Text, "Market") {
		t.Fatalf("created = %v, err = %v, text:\n%s", created, err, a.Text)
	}
}

func TestTheDigestIsBuiltWithoutTheBlockWhenHappeningsCannotBeRead(t *testing.T) {
	for name, listings := range map[string]*fakeListings{
		"happenings": {day: time.Friday, err: errors.New("relation is gone")},
		"setting":    {day: time.Friday, dayErr: errors.New("relation is gone"), stored: []happenings.Listed{onDays("Market", "", "", 19)}},
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			before := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			defer slog.SetDefault(before)
			if a := weekendDigest(t, listings, dec(18)); a.SelectedCount != 3 || hasWeekend(a) {
				t.Fatalf("want the three items and no block:\n%s", a.Text)
			}
			if out := log.String(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "relation is gone") {
				t.Errorf("the failure is not logged:\n%s", out)
			}
		})
	}
}
