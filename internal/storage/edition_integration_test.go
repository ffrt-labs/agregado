//go:build integration

package storage

import (
	"context"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

func day(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

// dbNow is the database's LOCALTIMESTAMP, the clock enriched_at is stamped by.
func dbNow(t *testing.T, db *DB) time.Time {
	t.Helper()
	var now time.Time
	if err := db.pool.QueryRow(context.Background(), `SELECT LOCALTIMESTAMP`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	return now
}

func edition(d int, subject string, ids ...string) digestartifact.Artifact {
	a := digestartifact.Artifact{Date: day(d), Subject: subject, HTML: "<p>" + subject + "</p>", Text: subject,
		CandidateCount: 5, FloorPassCount: 3, SelectedCount: len(ids)}
	for _, id := range ids {
		item := digestartifact.Item{Section: digestartifact.SectionForYou}
		item.ID, item.Title = id, "title "+id
		a.Items = append(a.Items, item)
	}
	return a
}

// The first Edition saved for a day is the one kept; a second build of the
// day gets it back.
func TestAnEditionIsSavedOncePerDay(t *testing.T) {
	ctx := context.Background()
	repo := NewDigestArtifactRepo(migratedDB(t))
	if _, found, err := repo.Find(ctx, day(3)); err != nil || found {
		t.Fatalf("find before save = %v, %v", found, err)
	}
	if _, found, err := repo.Latest(ctx); err != nil || found {
		t.Fatalf("latest before save = %v, %v", found, err)
	}
	first := edition(3, "first", "a1", "a2")
	first.WindowStart, first.WindowEnd = time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC), time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	saved, isNew, err := repo.Save(ctx, first)
	if err != nil || !isNew || saved.ID == "" {
		t.Fatalf("first save = %+v, %v, %v", saved, isNew, err)
	}
	again, isNew, err := repo.Save(ctx, edition(3, "second", "b1"))
	if err != nil || isNew || again.ID != saved.ID || again.Subject != "first" || len(again.Items) != 2 ||
		again.Items[1].ID != "a2" || again.Items[1].Title != "title a2" || again.Items[1].Section != digestartifact.SectionForYou ||
		again.CandidateCount != 5 || again.FloorPassCount != 3 || again.SelectedCount != 2 || again.HTML != "<p>first</p>" ||
		!again.WindowStart.Equal(first.WindowStart) || !again.WindowEnd.Equal(first.WindowEnd) || !again.Date.Equal(day(3)) {
		t.Errorf("second save returned %+v, %v, %v; want the first Edition", again, isNew, err)
	}
}

func TestTheLatestEditionIsTheNewestDayAndListIsNewestFirst(t *testing.T) {
	ctx := context.Background()
	repo := NewDigestArtifactRepo(migratedDB(t))
	for _, a := range []digestartifact.Artifact{edition(2, "two", "x"), edition(4, "four"), edition(3, "three", "y", "z")} {
		if _, _, err := repo.Save(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	latest, found, err := repo.Latest(ctx)
	if err != nil || !found || latest.Subject != "four" || len(latest.Items) != 0 {
		t.Errorf("latest = %+v, %v, %v", latest, found, err)
	}
	list, err := repo.List(ctx)
	if err != nil || len(list) != 3 || list[0].Subject != "four" || list[1].Subject != "three" || list[1].SelectedCount != 2 ||
		!list[1].Date.Equal(day(3)) || list[2].Subject != "two" {
		t.Errorf("list = %+v, %v", list, err)
	}
}

// The candidate pool starts where the previous Edition's window ended,
// never further back than the lookback, and holds only completed Articles,
// highest Score first, a Roundup item by the URL it links to.
func TestCandidatesAreTheArticlesEnrichedSinceThePreviousEdition(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewDigestArtifactRepo(db)
	at := func(r articleindex.Record, ago time.Duration) articleindex.Record {
		a := enriched(t, db, r)
		exec(t, db, `UPDATE article_index SET enriched_at = LOCALTIMESTAMP - make_interval(secs => $2) WHERE id = $1`, a.ID, ago.Seconds())
		return a
	}
	at(articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "too-old", Title: "too old", Score: 5}, 100*time.Hour)
	at(articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "before", Title: "before", Score: 5}, 30*time.Hour)
	at(articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "low", Title: "low", Score: 2, Tags: []string{"x"}}, time.Hour)
	high := at(articleindex.Record{MinifluxEntryID: 1, SourceID: "9", CanonicalURL: "high", Title: "high", Author: "Ana", Summary: "S.", Score: 4, Tags: []string{"y"}}, 2*time.Hour)
	issue := at(articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "issue", Title: "issue", Kind: articleindex.KindRoundupIssue}, time.Hour)
	item := at(articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "issue#1", Title: "item", Kind: articleindex.KindRoundupItem,
		ParentID: issue.ID, Position: 1, LinksTo: "https://outlet/item", Score: 3, Tags: []string{"z"}}, time.Hour)
	if _, _, err := NewArticleIndexRepo(db).Create(ctx, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "processing", Title: "processing"}); err != nil {
		t.Fatal(err)
	}

	// No previous Edition: the lookback bounds the pool.
	pool, err := repo.Candidates(ctx, day(15), 72*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(pool.Articles); !equal(got, []string{"before", "high", "item", "low"}) {
		t.Errorf("without an Edition, candidates = %v", got)
	}
	if pool.MinCoverage != stories.DefaultMinCoverage || !pool.Until.After(pool.Since) {
		t.Errorf("pool = since %v until %v, min coverage %d", pool.Since, pool.Until, pool.MinCoverage)
	}

	// The previous Edition ended a day ago: the pool starts there. An
	// Edition of the same day or later does not count.
	previous := edition(14, "yesterday")
	previous.WindowStart, previous.WindowEnd = dbNow(t, db).Add(-48*time.Hour), dbNow(t, db).Add(-24*time.Hour)
	if _, _, err := repo.Save(ctx, previous); err != nil {
		t.Fatal(err)
	}
	later := edition(16, "tomorrow")
	later.WindowStart, later.WindowEnd = dbNow(t, db).Add(-90*time.Minute), dbNow(t, db).Add(-90*time.Minute)
	if _, _, err := repo.Save(ctx, later); err != nil {
		t.Fatal(err)
	}
	pool, err = repo.Candidates(ctx, day(15), 72*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(pool.Articles); !equal(got, []string{"high", "item", "low"}) {
		t.Fatalf("after an Edition, candidates = %v", got)
	}
	h := pool.Articles[0]
	if h.ID != high.ID || h.CanonicalURL != "high" || h.Source != "9" || h.Author != "Ana" || h.Summary != "S." ||
		h.Score != 4 || len(h.Topics) != 1 || h.Topics[0] != "y" {
		t.Errorf("high = %+v", h)
	}
	if it := pool.Articles[1]; it.ID != item.ID || it.CanonicalURL != "https://outlet/item" {
		t.Errorf("item = %+v, want its link as its URL", it)
	}
}

func titles(as []digestartifact.Article) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.Title
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The pool's Stories are those with a member enriched in its window.
func TestCandidatesCarryTheStoriesActiveInTheWindow(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "a", Title: "a", Score: 3})
	b := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "b", Title: "b", Score: 3})
	id, err := NewStoryRepo(db).Join(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewSettingsRepo(db).SetMinCoverage(ctx, 3); err != nil {
		t.Fatal(err)
	}
	pool, err := NewDigestArtifactRepo(db).Candidates(ctx, day(15), 72*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(pool.Stories) != 1 || pool.Stories[0].ID != id || len(pool.Stories[0].Members) != 2 || pool.MinCoverage != 3 {
		t.Errorf("pool stories = %+v, min coverage %d", pool.Stories, pool.MinCoverage)
	}
}

// A Story's Write-up for an Edition is written once; the first save wins.
// Its undated page shows the newest one of a saved Edition.
func TestAWriteUpIsSavedOncePerEdition(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "a", Title: "a", Score: 3})
	b := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "b", Title: "b", Score: 3})
	id, err := NewStoryRepo(db).Join(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	repo := NewWriteUpRepo(db)
	write := func(d int, title string) writeups.WriteUp {
		w, err := repo.SaveWriteUp(ctx, day(d), writeups.WriteUp{StoryID: id, Sources: []writeups.Source{{ArticleID: a.ID, Title: title}}})
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	write(3, "first")
	if got := write(3, "second"); len(got.Sources) != 1 || got.Sources[0].Title != "first" {
		t.Errorf("second save = %+v, want the first", got)
	}
	write(4, "next day")

	// Day 4's Edition was never saved (an empty Digest), so day 3's is the latest.
	if _, _, err := NewDigestArtifactRepo(db).Save(ctx, edition(3, "three", id)); err != nil {
		t.Fatal(err)
	}
	latest, d, found, err := repo.LatestWriteUp(ctx, id)
	if err != nil || !found || !d.Equal(day(3)) || latest.Sources[0].Title != "first" {
		t.Errorf("latest = %+v, %v, %v, %v", latest, d, found, err)
	}
	all, err := repo.WriteUps(ctx, day(4))
	if err != nil || len(all) != 1 || all[id].Sources[0].Title != "next day" {
		t.Errorf("day 4 write-ups = %+v, %v", all, err)
	}
	if _, found, err := repo.WriteUp(ctx, day(5), id); err != nil || found {
		t.Errorf("day 5 write-up found = %v, %v", found, err)
	}
}

// A Story in the window is dated by the latest earlier Digest that showed it;
// one only written for an Edition was not shown.
func TestCandidatesDateAStoryByTheLastDigestThatShowedIt(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewDigestArtifactRepo(db)
	shown, written := story(t, db, "shown"), story(t, db, "written")
	publish(t, db, shown, 2, "first")
	publish(t, db, shown, 3, "second")
	if _, err := NewWriteUpRepo(db).SaveWriteUp(ctx, day(3), writeups.WriteUp{StoryID: written}); err != nil {
		t.Fatal(err)
	}
	// Digests of the day itself or later do not count, and a null selection
	// is skipped.
	publish(t, db, shown, 5, "later")
	exec(t, db, `UPDATE digest_artifacts SET window_end = NOW() - INTERVAL '1 day'`)
	exec(t, db, `INSERT INTO digest_artifacts (digest_date, subject, html, plain_text, selection, candidate_count, floor_pass_count, selected_count, window_end)
		VALUES ('2026-12-01', '', '', '', 'null', 0, 0, 0, NOW() - INTERVAL '2 days')`)
	exec(t, db, `UPDATE article_index SET enriched_at = NOW() - INTERVAL '1 hour'`)

	pool, err := repo.Candidates(ctx, day(5), 72*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]time.Time{}
	for _, s := range pool.Stories {
		got[s.ID] = s.SeenOn
	}
	if len(got) != 2 || !got[shown].Equal(day(3)) || !got[written].IsZero() {
		t.Errorf("seen = %v, want %s on day 3 and %s never", got, shown, written)
	}
}
