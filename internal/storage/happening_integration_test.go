//go:build integration

package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/happenings"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// listingsIssue claims an issue of the Listings Source "7".
func listingsIssue(t *testing.T, db *DB, url string) articleindex.Record {
	t.Helper()
	issue, isNew, err := NewArticleIndexRepo(db).Create(context.Background(), articleindex.Record{
		MinifluxEntryID: 41, SourceID: "7", CanonicalURL: url, Title: "Unser Wochenende", Kind: articleindex.KindListingsIssue})
	if err != nil || !isNew {
		t.Fatalf("create issue: new=%v, %v", isNew, err)
	}
	return issue
}

var announcedFor = happenings.Period{Start: day(18), End: day(20)}

func dated(title, clock string, days ...time.Time) happenings.Happening {
	return happenings.Happening{Title: title, Time: clock,
		When:      happenings.When{Start: days[0], End: days[len(days)-1], Days: days},
		Announced: happenings.Announcement{Headline: "Orig " + title, DateText: "So 16 Uhr", Period: announcedFor}}
}

// Coming Up lists what was saved in the order it happens, the date unclear
// last, each with its checked dates and how it was announced.
func TestComingUpListsTheStoredHappeningsByDate(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"7": sources.Listings})
	repo := NewHappeningRepo(db)
	issue := listingsIssue(t, db, "https://bridge.example/p/weekend-51")

	unclear := happenings.Happening{Title: "Flea market", Announced: happenings.Announcement{DateText: "Sa, 20.12.", Period: announcedFor}}
	organ := dated("Organ music", "16:00", day(20))
	organ.Description, organ.Venue, organ.District, organ.URL = "Baroque.", "Lindenkirche", "Friedenau", "https://lindenkirche.example/orgel"
	lanterns := happenings.Happening{Title: "Lantern garden", When: happenings.When{Start: day(18), End: day(18).AddDate(0, 0, 16)},
		Announced: happenings.Announcement{Period: announcedFor}}
	if err := repo.SaveHappenings(ctx, issue.ID, []happenings.Happening{unclear, organ, dated("Brunch", "11:00", day(20)), lanterns, dated("Two nights", "", day(18), day(19))}); err != nil {
		t.Fatal(err)
	}

	got, err := repo.ComingUp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	byTitle := map[string]happenings.Listed{}
	for _, h := range got {
		order = append(order, h.Title)
		byTitle[h.Title] = h
	}
	if !equal(order, []string{"Two nights", "Lantern garden", "Brunch", "Organ music", "Flea market"}) {
		t.Fatalf("order = %v", order)
	}
	if h := byTitle["Organ music"]; h.Description != "Baroque." || h.Venue != "Lindenkirche" || h.District != "Friedenau" ||
		h.URL != "https://lindenkirche.example/orgel" || h.Time != "16:00" || len(h.When.Days) != 1 || !h.When.Days[0].Equal(day(20)) ||
		h.Announced != organ.Announced {
		t.Errorf("organ = %+v", h)
	}
	if h := byTitle["Lantern garden"]; !h.When.Run() || h.When.End.Format(time.DateOnly) != "2027-01-03" || h.URL != "" {
		t.Errorf("lanterns = %+v, want a run ending 2027-01-03", h)
	}
	if h := byTitle["Flea market"]; !h.When.Unclear() || h.Announced.DateText != "Sa, 20.12." || !h.Announced.Period.End.Equal(day(20)) {
		t.Errorf("market = %+v, want it date unclear with its words", h)
	}

	// The issue is complete, so a re-delivery finds the claim and stops.
	again, isNew, err := NewArticleIndexRepo(db).Create(ctx, articleindex.Record{MinifluxEntryID: 42, CanonicalURL: issue.CanonicalURL, Title: "x", Kind: articleindex.KindListingsIssue})
	if err != nil || isNew || again.Status != articleindex.Complete || again.Kind != articleindex.KindListingsIssue {
		t.Errorf("re-delivery = %+v, new=%v, %v", again, isNew, err)
	}
}

// A Happening several issues announced is listed once, naming each Source
// once, the first to announce it first, with its newest announcement.
func TestComingUpNamesEachSourceThatAnnouncedAHappeningOnce(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"7": sources.Listings, "8": sources.Listings, "9": sources.Listings})
	exec(t, db, `UPDATE source_types SET title = CASE source_id WHEN '7' THEN 'visitBerlin' WHEN '8' THEN 'Rausgegangen' ELSE '' END`)
	repo := NewHappeningRepo(db)
	first := listingsIssue(t, db, "https://bridge.example/p/weekend-51")
	if err := repo.SaveHappenings(ctx, first.ID, []happenings.Happening{dated("Organ music", "16:00", day(20)), dated("Brunch", "17:00", day(20))}); err != nil {
		t.Fatal(err)
	}
	// Later issues announce the first again: visitBerlin's next one, and two
	// other Sources', one of them with no title stored.
	for i, source := range []string{"7", "8", "9"} {
		exec(t, db, `
			WITH issue AS (
			    INSERT INTO article_index (source_id, canonical_url, title, kind, processing_status, created_at)
			    VALUES ($1, $2, 'Next', 'listings_issue', 'complete', NOW() + make_interval(hours => $3)) RETURNING id
			)
			INSERT INTO happening_announcements (issue_id, position, happening_id, headline, date_text, period_start, period_end)
			SELECT issue.id, 1, h.id, 'Again ' || $1, 'So', '2026-12-20', '2026-12-26'::date + $3 FROM issue, happenings h WHERE h.title = 'Organ music'`,
			source, "https://bridge.example/p/next-"+source, i+1)
	}

	got, err := repo.ComingUp(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("%d Happenings, %v; want 2", len(got), err)
	}
	if organ := got[0]; organ.Title != "Organ music" || !equal(organ.Sources, []string{"visitBerlin", "Rausgegangen", "Source 9"}) ||
		organ.Announced.Headline != "Again 9" || organ.Announced.Period.End.Format(time.DateOnly) != "2026-12-29" {
		t.Errorf("organ = %+v, want it to name three Sources and carry its newest announcement", organ)
	}
	if brunch := got[1]; !equal(brunch.Sources, []string{"visitBerlin"}) {
		t.Errorf("brunch = %+v, want visitBerlin alone", brunch)
	}
}

// An issue is saved whole or not at all, and never twice.
func TestAnIssuesHappeningsAreSavedOnceAndTogether(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewHappeningRepo(db)
	issue := listingsIssue(t, db, "https://bridge.example/p/weekend-51")
	broken := dated("Broken", "", day(20))
	broken.When.End = day(19)
	if err := repo.SaveHappenings(ctx, issue.ID, []happenings.Happening{dated("Fine", "", day(20)), broken}); err == nil {
		t.Fatal("a Happening ending before it starts was stored")
	}
	if got, err := repo.ComingUp(ctx); err != nil || len(got) != 0 {
		t.Errorf("after a failed save, %d Happenings are stored, %v; want none", len(got), err)
	}
	if err := repo.SaveHappenings(ctx, issue.ID, []happenings.Happening{dated("Fine", "", day(20))}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveHappenings(ctx, issue.ID, []happenings.Happening{dated("Fine", "", day(20))}); err == nil {
		t.Error("an issue already read was saved again")
	}
	if got, err := repo.ComingUp(ctx); err != nil || len(got) != 1 {
		t.Errorf("%d Happenings, %v; want 1", len(got), err)
	}
}

// A Listings issue row is not an Article anywhere: not a Digest candidate, a
// Story's neighbour or link target, a page, an Open or a preference signal.
func TestAListingsIssueIsNeverAnArticle(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"7": sources.Listings, "o": sources.Outlet, "r": sources.Roundup})
	issue := listingsIssue(t, db, "https://bridge.example/p/weekend-51")
	if err := NewHappeningRepo(db).SaveHappenings(ctx, issue.ID, []happenings.Happening{dated("Organ music", "", day(20))}); err != nil {
		t.Fatal(err)
	}
	index, storyRepo := NewArticleIndexRepo(db), NewStoryRepo(db)
	article := embedded(t, db, "https://outlet/a", "o", model, 1, 0)
	// Even as the Source is typed an Outlet later, its past issue stays out.
	exec(t, db, `UPDATE source_types SET type = 'outlet' WHERE source_id = '7'`)

	if pool, err := NewDigestArtifactRepo(db).Candidates(ctx, day(20), 72*time.Hour); err != nil || len(pool.Articles) != 1 || pool.Articles[0].ID != article.ID {
		t.Errorf("candidates = %v, %v; want the Outlet's Article alone", titles(pool.Articles), err)
	}
	if near, err := storyRepo.Neighbours(ctx, article.ID, stories.Vector{Model: model, Values: []float32{1, 0}}, nearQuery); err != nil || len(near) != 0 {
		t.Errorf("neighbours = %v, %v; want none", ids(near), err)
	}
	if m, ok, err := storyRepo.Linked(ctx, article.ID, []string{issue.CanonicalURL}); err != nil || ok {
		t.Errorf("a link to the issue found %+v, %v", m, err)
	}
	if _, err := index.Article(ctx, issue.ID); !errors.Is(err, preferenceexport.ErrNotFound) {
		t.Errorf("the issue has an Article page: %v", err)
	}
	if _, _, err := index.Open(ctx, issue.ID); !errors.Is(err, preferenceexport.ErrNotFound) {
		t.Errorf("the issue was opened: %v", err)
	}
	if _, err := NewExplicitFeedbackRepo(db).SetCurrent(ctx, issue.ID, "up"); err != nil {
		t.Fatal(err)
	}
	if signals, err := index.Signals(ctx); err != nil || len(signals) != 0 {
		t.Errorf("signals = %+v, %v; want none", signals, err)
	}
	if hits, err := NewSearchRepo(db).Keyword(ctx, "Wochenende", 10); err != nil || len(hits) != 0 {
		t.Errorf("search found %v, %v", hitIDs(hits), err)
	}
}
