//go:build integration

package storage

import (
	"context"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/happenings"
	"github.com/felipeafreitas/agregado/internal/sources"
)

// issueOf claims an issue of the Listings Source sourceID.
func issueOf(t *testing.T, db *DB, sourceID, url string) string {
	t.Helper()
	issue, isNew, err := NewArticleIndexRepo(db).Create(context.Background(), articleindex.Record{
		MinifluxEntryID: 41, SourceID: sourceID, CanonicalURL: url, Title: "What's on", Kind: articleindex.KindListingsIssue})
	if err != nil || !isNew {
		t.Fatalf("create issue: new=%v, %v", isNew, err)
	}
	return issue.ID
}

func runAt(title, venue, link string, from, until time.Time) happenings.Happening {
	return happenings.Happening{Title: title, Venue: venue, URL: link, When: happenings.When{Start: from, End: until},
		Announced: happenings.Announcement{Headline: "Orig " + title, DateText: "daily", URL: link, Period: announcedFor}}
}

// saveMatching saves entry as announced by the issue, as the same thing as
// the stored Happening it could be, if there is one.
func saveMatching(t *testing.T, repo *HappeningRepo, issueID string, entry happenings.Happening) {
	t.Helper()
	ctx := context.Background()
	stored, err := repo.Overlapping(ctx, entry.When.Start, entry.When.End)
	if err != nil {
		t.Fatal(err)
	}
	if found := happenings.Candidates(entry, stored); len(found) > 0 {
		entry = happenings.Merge(found[0], entry)
	}
	if err := repo.SaveHappenings(ctx, issueID, []happenings.Happening{entry}); err != nil {
		t.Fatal(err)
	}
}

// announcers are the Sources that announced the only stored Happening, each
// once, and the links they gave.
func announcers(t *testing.T, db *DB) (sourceIDs, links []string) {
	t.Helper()
	var n int
	if err := db.pool.QueryRow(context.Background(), `
		SELECT count(DISTINCT h.id), array_agg(DISTINCT i.source_id), array_agg(DISTINCT a.url)
		FROM happenings h JOIN happening_announcements a ON a.happening_id = h.id JOIN article_index i ON i.id = a.issue_id`).Scan(&n, &sourceIDs, &links); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d Happenings are stored, want 1", n)
	}
	return sourceIDs, links
}

func TestARunInConsecutiveIssuesOfOneNewsletterIsStoredOnce(t *testing.T) {
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"7": sources.Listings})
	repo := NewHappeningRepo(db)
	saveMatching(t, repo, issueOf(t, db, "7", "https://bridge.example/p/51"), runAt("Lanterns", "Orangerie", "https://weekend.example/1", day(18), day(27)))
	saveMatching(t, repo, issueOf(t, db, "7", "https://bridge.example/p/52"), runAt("Lantern garden", "Orangerie Berlin", "https://weekend.example/2", day(25), day(31)))

	if ids, links := announcers(t, db); !equal(ids, []string{"7"}) || !equal(links, []string{"https://weekend.example/1", "https://weekend.example/2"}) {
		t.Errorf("announced by %v with %v, want the newsletter once and both links", ids, links)
	}
	got, err := repo.Overlapping(context.Background(), day(18), day(18))
	if err != nil || len(got) != 1 {
		t.Fatalf("stored %+v, %v", got, err)
	}
	if h := got[0]; h.Title != "Lanterns" || h.URL != "https://weekend.example/1" || !h.When.Run() || !h.When.Start.Equal(day(18)) || !h.When.End.Equal(day(31)) ||
		!equal(h.Headlines, []string{"Orig Lanterns", "Orig Lantern garden"}) {
		t.Errorf("stored %+v, want the first title and link, 18 to 31 December, and both headlines", h)
	}

	// The page goes by the later end: still open once the first issue's is past.
	listed, err := repo.Stored(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if up := happenings.ComingUp(listed, day(30)); len(up.Running) != 1 || len(up.Days)+len(up.Unclear) != 0 || !equal(up.Running[0].Sources, []string{"Source 7"}) {
		t.Errorf("on the 30th the page has %+v, want one run still going, naming the newsletter once", up)
	}
	if up := happenings.ComingUp(listed, day(31).AddDate(0, 0, 1)); len(up.Running) != 0 {
		t.Errorf("after its later end the page still has %+v", up.Running)
	}
}

// What an issue leaves unsaid is stored, so a later issue that says it is
// believed: here an end, then nothing about the opening.
func TestWhatAnIssueDoesNotSayOfARunIsStoredUntilAnotherDoes(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewHappeningRepo(db)
	since := runAt("Toys", "Museum am Ostpark", "", day(1), day(20))
	since.When.NoEnd = true
	saveMatching(t, repo, issueOf(t, db, "7", "https://bridge.example/p/51"), since)
	check := func(noEnd bool, end time.Time) {
		t.Helper()
		listed, err := repo.Stored(ctx)
		if err != nil || len(listed) != 1 {
			t.Fatalf("stored %+v, %v; want one", listed, err)
		}
		matching, err := repo.Overlapping(ctx, day(1), day(1))
		if err != nil || len(matching) != 1 {
			t.Fatalf("overlapping %+v, %v; want one", matching, err)
		}
		for _, w := range []happenings.When{listed[0].When, matching[0].When} {
			if w.NoStart || w.NoEnd != noEnd || !w.Start.Equal(day(1)) || !w.End.Equal(end) {
				t.Errorf("stored %+v, want it open since the 1st, listed to %s, no end given = %v", w, end, noEnd)
			}
		}
	}
	check(true, day(20))
	until := runAt("Toys", "Museum am Ostpark", "", day(18), day(31))
	until.When.NoStart = true
	saveMatching(t, repo, issueOf(t, db, "8", "https://bridge.example/q/9"), until)
	check(false, day(31))
}

// A second issue naming more days, or none that can be read, leaves the page
// right: the joined Happening is under its next day, and the date unclear one
// stays its own until its issue's period ends.
func TestAHappeningAnnouncedAgainWithOtherDatesIsGroupedByAllOfThem(t *testing.T) {
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"7": sources.Listings, "8": sources.Listings, "9": sources.Listings})
	repo := NewHappeningRepo(db)
	show := dated("The Paper Owls", "20:00", day(20))
	show.Venue = "Tempodrom"
	saveMatching(t, repo, issueOf(t, db, "7", "https://bridge.example/p/51"), show)
	show.When = happenings.When{Start: day(20), End: day(23), Days: []time.Time{day(20), day(23)}}
	saveMatching(t, repo, issueOf(t, db, "8", "https://bridge.example/q/9"), show)
	show.When, show.Time, show.Announced.DateText = happenings.When{}, "", "soon"
	saveMatching(t, repo, issueOf(t, db, "9", "https://bridge.example/r/3"), show)

	listed, err := repo.Stored(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	up := happenings.ComingUp(listed, day(20))
	if len(up.Days) != 1 || !up.Days[0].Day.Equal(day(20)) || len(up.Days[0].Happenings) != 1 || len(up.Running) != 0 ||
		len(up.Unclear) != 1 || !equal(up.Unclear[0].Sources, []string{"Source 9"}) {
		t.Fatalf("on the 20th the page has %+v, want the show once under that day and the date unclear one apart", up)
	}
	up = happenings.ComingUp(listed, day(21))
	if len(up.Days) != 1 || !up.Days[0].Day.Equal(day(23)) || len(up.Days[0].Happenings) != 1 || len(up.Unclear) != 0 ||
		!equal(up.Days[0].Happenings[0].Sources, []string{"Source 7", "Source 8"}) {
		t.Errorf("on the 21st the page has %+v, want the show alone, under the 23rd, naming both newsletters", up)
	}
}

func TestAHappeningNamesEveryNewsletterThatAnnouncedIt(t *testing.T) {
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"7": sources.Listings, "8": sources.Listings})
	exec(t, db, `UPDATE source_types SET title = CASE source_id WHEN '7' THEN 'visitBerlin' ELSE 'Rausgegangen' END`)
	repo := NewHappeningRepo(db)
	show := dated("Die Papiereulen", "20:00", day(20))
	show.Venue, show.Announced.URL = "Tempodrom, Kreuzberg", "https://weekend.example/owls"
	saveMatching(t, repo, issueOf(t, db, "7", "https://bridge.example/p/51"), show)
	show = dated("The Paper Owls", "", day(20))
	show.Venue, show.Announced.URL = "Tempodrom Berlin", "https://cityguide.example/owls"
	saveMatching(t, repo, issueOf(t, db, "8", "https://bridge.example/q/9"), show)
	if ids, links := announcers(t, db); !equal(ids, []string{"7", "8"}) || len(links) != 2 {
		t.Errorf("announced by %v with %v, want both newsletters and their links", ids, links)
	}
	got, err := repo.Overlapping(context.Background(), day(20), day(20))
	if err != nil || len(got) != 1 || got[0].Time != "20:00" || len(got[0].When.Days) != 1 {
		t.Errorf("stored %+v, %v; want the 20th at 20:00", got, err)
	}

	listed, err := repo.Stored(context.Background())
	if err != nil || len(listed) != 1 {
		t.Fatalf("the page lists %+v, %v; want the show once", listed, err)
	}
	if h := listed[0]; h.ID != got[0].ID || h.Title != "Die Papiereulen" || !equal(h.Sources, []string{"visitBerlin", "Rausgegangen"}) || h.Announced.URL == "" {
		t.Errorf("the page lists %+v, want the stored show naming both newsletters", h)
	}
}

func TestOverlappingLeavesOutOtherDatesAndTheDateUnclear(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewHappeningRepo(db)
	unclear := happenings.Happening{Title: "Flea market", Announced: happenings.Announcement{DateText: "soon", Period: announcedFor}}
	if err := repo.SaveHappenings(ctx, issueOf(t, db, "7", "https://bridge.example/p/51"), []happenings.Happening{
		unclear, dated("Before", "", day(17)), dated("First day", "", day(18)), runAt("Going", "", "", day(1), day(31)), dated("Last day", "", day(20)), dated("After", "", day(21))}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Overlapping(ctx, day(18), day(20))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, h := range got {
		found[h.Title] = true
	}
	if len(got) != 3 || !found["First day"] || !found["Going"] || !found["Last day"] {
		t.Errorf("found %v, want First day, Going and Last day", found)
	}

	// A Happening that is not stored cannot be announced again.
	ghost := dated("Ghost", "", day(20))
	ghost.ID = "00000000-0000-0000-0000-000000000000"
	if err := repo.SaveHappenings(ctx, issueOf(t, db, "7", "https://bridge.example/p/52"), []happenings.Happening{ghost}); err == nil {
		t.Error("an issue announcing a Happening that is not stored was saved")
	}
}
