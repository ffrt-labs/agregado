//go:build integration

package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/pwa"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

const model = "fake:embed"

var nearQuery = stories.NeighbourQuery{MaxDistance: 0.5, Limit: 10, Lookback: 48 * time.Hour}

// typed gives each Source id its type and title.
func typed(t *testing.T, db *DB, types map[string]sources.Type) {
	t.Helper()
	for id, typ := range types {
		exec(t, db, `INSERT INTO source_types (source_id, type, title) VALUES ($1, $2, $3)`, id, string(typ), "Source "+id)
	}
}

// embedded is an enriched Article of sourceID with embedding v of model.
func embedded(t *testing.T, db *DB, url, sourceID, model string, v ...float32) articleindex.Record {
	t.Helper()
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: sourceID, CanonicalURL: url, Title: url, Score: 3, Tags: []string{"t"}})
	if err := NewStoryRepo(db).SaveEmbedding(context.Background(), a.ID, stories.Vector{Model: model, Values: v}); err != nil {
		t.Fatalf("embed %s: %v", url, err)
	}
	return a
}

func ids(cs []stories.Candidate) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Title
	}
	return out
}

// The neighbour search finds recent, complete Articles of Outlets and
// Roundups embedded by the same model, within the distance, nearest first.
func TestNeighboursAreNearRecentOutletArticlesOfTheSameModel(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"o": sources.Outlet, "r": sources.Roundup, "v": sources.Voice})
	repo := NewStoryRepo(db)

	self := embedded(t, db, "self", "o", model, 1, 0, 0)
	embedded(t, db, "nearest", "o", model, 1, 0.1, 0)
	embedded(t, db, "near roundup", "r", model, 1, 0.4, 0)
	embedded(t, db, "far", "o", model, 0, 1, 0)
	embedded(t, db, "voice", "v", model, 1, 0, 0)
	embedded(t, db, "untyped", "", model, 1, 0, 0)
	// Another model, another dimension: never compared.
	embedded(t, db, "other model", "o", "other:embed", 1, 0, 0, 0, 0)
	stale := embedded(t, db, "stale", "o", model, 1, 0, 0)
	exec(t, db, `UPDATE article_index SET enriched_at = NOW() - INTERVAL '3 days' WHERE id = $1`, stale.ID)
	pending, _, err := NewArticleIndexRepo(db).Create(ctx, articleindex.Record{MinifluxEntryID: 1, SourceID: "o", CanonicalURL: "pending", Title: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveEmbedding(ctx, pending.ID, stories.Vector{Model: model, Values: []float32{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}

	got, err := repo.Neighbours(ctx, self.ID, stories.Vector{Model: model, Values: []float32{1, 0, 0}}, nearQuery)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Title != "nearest" || got[1].Title != "near roundup" {
		t.Fatalf("neighbours = %v, want [nearest near roundup]", ids(got))
	}
	if got[0].Distance <= 0 || got[0].Distance >= got[1].Distance || got[0].SourceType != sources.Outlet ||
		got[0].SourceTitle != "Source o" || got[0].Score != 3 || len(got[0].Tags) != 1 {
		t.Errorf("nearest = %+v", got[0])
	}

	q := nearQuery
	q.Limit = 1
	if got, err := repo.Neighbours(ctx, self.ID, stories.Vector{Model: model, Values: []float32{1, 0, 0}}, q); err != nil || len(got) != 1 || got[0].Title != "nearest" {
		t.Errorf("limit 1 = %v, %v", ids(got), err)
	}
}

// Saving an Article's embedding again replaces it, model and all.
func TestAReEmbeddedArticleIsComparedByItsNewModel(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"o": sources.Outlet})
	repo := NewStoryRepo(db)
	self := embedded(t, db, "self", "o", "new:embed", 1, 0)
	other := embedded(t, db, "other", "o", model, 1, 0, 0)
	if err := repo.SaveEmbedding(ctx, other.ID, stories.Vector{Model: "new:embed", Values: []float32{1, 0.1}}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Neighbours(ctx, self.ID, stories.Vector{Model: "new:embed", Values: []float32{1, 0}}, nearQuery)
	if err != nil || len(got) != 1 || got[0].ArticleID != other.ID {
		t.Errorf("neighbours = %v, %v", ids(got), err)
	}
	if got, err := repo.Neighbours(ctx, self.ID, stories.Vector{Model: model, Values: []float32{1, 0, 0}}, nearQuery); err != nil || len(got) != 0 {
		t.Errorf("old model still found %v, %v", ids(got), err)
	}
}

// A neighbour's Story is read whole, in joining order, for the judge.
func TestStoryOfIsTheArticlesStoryWithAllItsMembers(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"o": sources.Outlet, "p": sources.Outlet})
	repo := NewStoryRepo(db)
	first := embedded(t, db, "first", "o", model, 1, 0)
	second := embedded(t, db, "second", "p", model, 1, 0)
	third := embedded(t, db, "third", "p", model, 1, 0)
	alone := embedded(t, db, "alone", "p", model, 1, 0)
	want, err := repo.Join(ctx, second.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Join(ctx, third.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	id, members, err := repo.StoryOf(ctx, second.ID)
	if err != nil || id != want || len(members) != 3 || members[2].ArticleID != third.ID {
		t.Errorf("StoryOf = %q, %+v, %v; want %q with 3 members, the third last", id, members, err, want)
	}
	if id, members, err := repo.StoryOf(ctx, alone.ID); err != nil || id != "" || len(members) != 0 {
		t.Errorf("StoryOf an Article in no Story = %q, %v, %v; want none", id, members, err)
	}
}

func TestASameEventVerdictIsKeptOnce(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewStoryRepo(db)
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "a", Title: "a", Score: 3})
	b := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "b", Title: "b", Score: 3})
	lo, hi := a.ID, b.ID
	if hi < lo {
		lo, hi = hi, lo
	}
	if same, ok, err := repo.Verdict(ctx, lo, hi); err != nil || ok || same {
		t.Fatalf("unjudged pair = %v, %v, %v", same, ok, err)
	}
	if err := repo.SaveVerdict(ctx, lo, hi, true); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveVerdict(ctx, lo, hi, false); err != nil {
		t.Fatal(err)
	}
	if same, ok, err := repo.Verdict(ctx, lo, hi); err != nil || !ok || !same {
		t.Errorf("judged pair = %v, %v, %v; want the first verdict, same", same, ok, err)
	}
}

// Join creates a Story for two loose Articles, adds a third to it, and
// puts an Article joining a member into that member's Story.
func TestJoinGrowsOneStory(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"1": sources.Outlet, "2": sources.Outlet, "3": sources.Outlet})
	repo := NewStoryRepo(db)
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "1", CanonicalURL: "a", Title: "a", Score: 2})
	b := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "2", CanonicalURL: "b", Title: "b", Score: 4})
	c := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "3", CanonicalURL: "c", Title: "c", Score: 3})

	id, err := repo.Join(ctx, b.ID, a.ID)
	if err != nil || id == "" {
		t.Fatalf("first join = %q, %v", id, err)
	}
	if again, err := repo.Join(ctx, c.ID, b.ID); err != nil || again != id {
		t.Fatalf("second join = %q, %v; want %q", again, err, id)
	}
	story, err := repo.Story(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(story.Members) != 3 || stories.Coverage(story.Members) != 3 || story.Vote != "" {
		t.Errorf("story = %+v", story)
	}
	// An Article already in a Story stays in it.
	d := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "1", CanonicalURL: "d", Title: "d", Score: 1})
	e := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "2", CanonicalURL: "e", Title: "e", Score: 1})
	other, err := repo.Join(ctx, e.ID, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Join(ctx, a.ID, d.ID); err != nil || got != other {
		t.Fatalf("join of a member = %q, %v", got, err)
	}
	if story, _ := repo.Story(ctx, id); len(story.Members) != 3 {
		t.Errorf("a member left its Story: %d members", len(story.Members))
	}
}

// Linked and LinkingItems tie a Roundup item to the reporting it links to.
func TestARoundupItemFindsTheArticleItLinksToAndBack(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"o": sources.Outlet, "r": sources.Roundup, "v": sources.Voice})
	repo := NewStoryRepo(db)
	target := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "o", CanonicalURL: "https://outlet/port", Title: "Port reopens", Score: 3})
	enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "v", CanonicalURL: "https://voice/port", Title: "A Voice", Score: 3})
	issue := enriched(t, db, articleindex.Record{MinifluxEntryID: 2, SourceID: "r", CanonicalURL: "https://roundup/9", Title: "Issue", Kind: articleindex.KindRoundupIssue})
	item := enriched(t, db, articleindex.Record{MinifluxEntryID: 2, SourceID: "r", CanonicalURL: "https://roundup/9#1", Title: "Item",
		Kind: articleindex.KindRoundupItem, ParentID: issue.ID, Position: 1, LinksTo: "https://outlet/port", Score: 3})

	m, ok, err := repo.Linked(ctx, item.ID, []string{"https://voice/port", "https://outlet/port", "https://roundup/9"})
	if err != nil || !ok || m.ArticleID != target.ID {
		t.Fatalf("linked = %+v, %v, %v", m, ok, err)
	}
	if _, ok, err := repo.Linked(ctx, item.ID, []string{"https://nowhere"}); err != nil || ok {
		t.Errorf("linked to nothing = %v, %v", ok, err)
	}

	items, err := repo.LinkingItems(ctx, target.ID, []string{"https://outlet/port"})
	if err != nil || len(items) != 1 || items[0].ArticleID != item.ID || items[0].LinksTo != "https://outlet/port" {
		t.Fatalf("linking items = %+v, %v", items, err)
	}
	if _, err := repo.Join(ctx, item.ID, target.ID); err != nil {
		t.Fatal(err)
	}
	if items, err := repo.LinkingItems(ctx, target.ID, []string{"https://outlet/port"}); err != nil || len(items) != 0 {
		t.Errorf("an item in a Story still links: %+v, %v", items, err)
	}
}

func TestAStoryKeepsItsFirstOpenAndOneCurrentVote(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewStoryRepo(db)
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "a", Title: "a", Score: 3})
	b := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "b", Title: "b", Score: 3})
	id, err := repo.Join(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	missing := "00000000-0000-0000-0000-000000000000"
	if err := repo.OpenStory(ctx, missing); !errors.Is(err, preferenceexport.ErrNotFound) {
		t.Errorf("open of a missing Story = %v", err)
	}
	if _, err := repo.VoteStory(ctx, missing, pwa.VoteUp); !errors.Is(err, preferenceexport.ErrNotFound) {
		t.Errorf("vote on a missing Story = %v", err)
	}
	if _, err := repo.Story(ctx, missing); !errors.Is(err, preferenceexport.ErrNotFound) {
		t.Errorf("missing Story = %v", err)
	}

	if err := repo.OpenStory(ctx, id); err != nil {
		t.Fatal(err)
	}
	first, err := repo.VoteStory(ctx, id, pwa.VoteUp)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := repo.VoteStory(ctx, id, pwa.VoteDown); err != nil || !again.Equal(first) {
		t.Errorf("second vote = %v, %v; want created_at %v", again, err, first)
	}
	story, err := repo.Story(ctx, id)
	if err != nil || story.Vote != "down" {
		t.Errorf("story vote = %q, %v", story.Vote, err)
	}
}

// A Story's Signal is one piece of evidence with the section of the newest
// Edition that showed it.
func TestAStorySignalCarriesItsHeadlineCoverageAndSection(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"1": sources.Outlet, "2": sources.Outlet})
	repo := NewStoryRepo(db)
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "1", CanonicalURL: "a", Title: "Strike ends", Score: 2, Tags: []string{"labour"}})
	b := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "2", CanonicalURL: "b", Title: "Port reopens", Score: 5, Tags: []string{"labour"}})
	id, err := repo.Join(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "1", CanonicalURL: "c", Title: "c", Score: 2})
	d := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, SourceID: "2", CanonicalURL: "d", Title: "d", Score: 2})
	if _, err := repo.Join(ctx, c.ID, d.ID); err != nil { // neither opened nor voted
		t.Fatal(err)
	}
	editions := NewDigestArtifactRepo(db)
	for day, section := range map[int]string{1: digestartifact.SectionForYou, 2: digestartifact.SectionHeadlines} {
		item := digestartifact.Item{Section: section}
		item.ID, item.Kind = id, digestartifact.KindStory
		if _, _, err := editions.Save(ctx, digestartifact.Artifact{Date: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC),
			Subject: "s", Items: []digestartifact.Item{item}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.OpenStory(ctx, id); err != nil {
		t.Fatal(err)
	}

	signals, err := repo.Signals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 1 {
		t.Fatalf("signals = %+v, want the opened Story only", signals)
	}
	s := signals[0]
	if s.Kind != preferenceexport.KindStory || s.StoryID != id || s.OpenedAt == nil || s.Title != "Port reopens" ||
		s.Coverage != 2 || len(s.Sources) != 2 || len(s.Tags) != 1 || s.Tags[0] != "labour" || s.Section != "Headlines" {
		t.Errorf("signal = %+v", s)
	}
}

// WindowStories are the Stories with a member enriched in the window, each
// with every member, also those enriched before it.
func TestWindowStoriesHoldEveryMemberOfAStoryActiveInTheWindow(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewStoryRepo(db)
	old := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "old", Title: "old", Score: 3})
	recent := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "recent", Title: "recent", Score: 3})
	id, err := repo.Join(ctx, recent.ID, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	gone1 := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "gone1", Title: "gone1", Score: 3})
	gone2 := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "gone2", Title: "gone2", Score: 3})
	if _, err := repo.Join(ctx, gone1.ID, gone2.ID); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `UPDATE article_index SET enriched_at = NOW() - INTERVAL '5 days' WHERE id IN ($1, $2, $3)`, old.ID, gone1.ID, gone2.ID)

	var now time.Time
	if err := db.pool.QueryRow(ctx, `SELECT LOCALTIMESTAMP`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	window, err := repo.WindowStories(ctx, now.Add(-24*time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(window) != 1 || window[0].ID != id || len(window[0].Members) != 2 {
		t.Errorf("window stories = %+v", window)
	}
}
