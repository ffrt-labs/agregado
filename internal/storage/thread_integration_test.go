//go:build integration

package storage

import (
	"context"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/threads"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// story is a new Story of two enriched Articles, created at the database's
// clock (so a later call makes a newer Story).
func story(t *testing.T, db *DB, name string) string {
	t.Helper()
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: name + "-a", Title: name, Score: 3})
	b := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: name + "-b", Title: name, Score: 3})
	id, err := NewStoryRepo(db).Join(context.Background(), a.ID, b.ID)
	if err != nil {
		t.Fatalf("join %s: %v", name, err)
	}
	return id
}

// publish saves storyID's Write-up for day d and that day's Edition, so
// the Write-up is one the reader got.
func publish(t *testing.T, db *DB, storyID string, d int, text string) {
	t.Helper()
	ctx := context.Background()
	w := writeups.WriteUp{StoryID: storyID, Summary: [][]writeups.Claim{{{Text: text, Cites: []string{"A1"}}}}}
	if _, err := NewWriteUpRepo(db).SaveWriteUp(ctx, day(d), w); err != nil {
		t.Fatalf("write-up %s day %d: %v", storyID, d, err)
	}
	if _, _, err := NewDigestArtifactRepo(db).Save(ctx, edition(d, "edition", storyID)); err != nil {
		t.Fatalf("edition day %d: %v", d, err)
	}
}

func firstClaim(w writeups.WriteUp) string {
	if len(w.Summary) == 0 || len(w.Summary[0]) == 0 {
		return ""
	}
	return w.Summary[0][0].Text
}

// A newer Story continues an earlier one once: the link is set only on the
// newer Story, its State and Thread show the earlier Story's Write-up of a
// past Edition, and a second Continue keeps the first link.
func TestAStoryContinuesAnEarlierPublishedStoryOnce(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewThreadRepo(db)
	earlier := story(t, db, "earlier")
	other := story(t, db, "other")
	newer := story(t, db, "newer")
	publish(t, db, earlier, 3, "Dockers walk out in Rotterdam.")

	if got, err := repo.State(ctx, earlier, day(4)); err != nil || got.Continues != "" || !got.WrittenBefore {
		t.Errorf("earlier's state on day 4 = %+v, %v; want written before", got, err)
	}
	if got, err := repo.State(ctx, earlier, day(3)); err != nil || got.WrittenBefore {
		t.Errorf("earlier's state on day 3 = %+v, %v; want not yet written", got, err)
	}
	if got, err := repo.State(ctx, "00000000-0000-0000-0000-000000000000", day(4)); err != nil || got != (threads.State{}) {
		t.Errorf("an unknown Story's state = %+v, %v", got, err)
	}

	got, found, err := repo.Earlier(ctx, earlier, day(4))
	if err != nil || !found || !got.Date.Equal(day(3)) || firstClaim(got.WriteUp) != "Dockers walk out in Rotterdam." {
		t.Errorf("earlier before day 4 = %+v, %v, %v", got, found, err)
	}
	if _, found, err := repo.Earlier(ctx, earlier, day(3)); err != nil || found {
		t.Errorf("earlier before day 3 found = %v, %v", found, err)
	}

	if linked, err := repo.Continue(ctx, newer, earlier); err != nil || linked != earlier {
		t.Fatalf("continue = %q, %v; want %q", linked, err, earlier)
	}
	if linked, err := repo.Continue(ctx, newer, other); err != nil || linked != earlier {
		t.Errorf("second continue = %q, %v; want the first link %q", linked, err, earlier)
	}
	if got, err := repo.State(ctx, newer, day(4)); err != nil || got.Continues != earlier || got.WrittenBefore {
		t.Errorf("newer's state = %+v, %v", got, err)
	}
	if got, err := repo.State(ctx, earlier, day(4)); err != nil || got.Continues != "" {
		t.Errorf("the earlier Story was linked too: %+v, %v", got, err)
	}

	thread, err := repo.Thread(ctx, newer, time.Time{})
	if err != nil || len(thread) != 1 || thread[0].StoryID != earlier || !thread[0].Date.Equal(day(3)) {
		t.Errorf("thread = %+v, %v", thread, err)
	}
	// Before day 3 the earlier Story had no Write-up, so its link would not
	// resolve: an older Edition's page shows no Thread.
	if thread, err := repo.Thread(ctx, newer, day(3)); err != nil || len(thread) != 0 {
		t.Errorf("thread before day 3 = %+v, %v", thread, err)
	}
}

// A Thread is listed newest first, back to its first Story.
func TestAThreadIsListedNewestFirst(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewThreadRepo(db)
	first, second, third := story(t, db, "first"), story(t, db, "second"), story(t, db, "third")
	publish(t, db, first, 2, "first")
	publish(t, db, second, 3, "second")
	for _, link := range [][2]string{{second, first}, {third, second}} {
		if _, err := repo.Continue(ctx, link[0], link[1]); err != nil {
			t.Fatal(err)
		}
	}
	thread, err := repo.Thread(ctx, third, time.Time{})
	if err != nil || len(thread) != 2 || thread[0].StoryID != second || thread[1].StoryID != first {
		t.Fatalf("thread = %+v, %v; want second, then first", thread, err)
	}
}

// Nearest finds earlier Stories published in the window by the same
// embedding model, within the distance; a Story's embedding of another
// model (another dimension) is never compared, and a Story another
// published Story already continues is left out.
func TestNearestIsAnEarlierPublishedStoryOfTheSameModel(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewThreadRepo(db)
	near, unpublished, far, continued := story(t, db, "near"), story(t, db, "unpublished"), story(t, db, "far"), story(t, db, "continued")
	follower := story(t, db, "follower")
	newer := story(t, db, "newer")
	embed := func(id, m string, v ...float32) {
		t.Helper()
		if err := repo.SaveStoryEmbedding(ctx, id, stories.Vector{Model: m, Values: v}); err != nil {
			t.Fatalf("embed: %v", err)
		}
	}
	embed(near, model, 1, 0)
	embed(near, "other:model", 0, 0, 1) // another dimension
	embed(unpublished, model, 1, 0)
	embed(far, model, 0, 1)
	embed(continued, model, 1, 0.1)
	embed(newer, model, 1, 0.05)
	// Re-saving replaces a Story's embedding of the model.
	embed(near, model, 1, 0.01)
	for _, id := range []string{near, far, continued} {
		publish(t, db, id, 3, id)
	}
	publish(t, db, follower, 4, "follower")
	if _, err := repo.Continue(ctx, follower, continued); err != nil {
		t.Fatal(err)
	}

	q := threads.Query{Since: day(1), Before: day(5), MaxDistance: 0.2, Limit: 5}
	got, err := repo.Nearest(ctx, newer, stories.Vector{Model: model, Values: []float32{1, 0}}, q)
	if err != nil || len(got) != 1 || got[0].StoryID != near || !got[0].Date.Equal(day(3)) {
		t.Fatalf("nearest = %+v, %v; want only %s", got, err, near)
	}
	// Before day 4 the follower was not published yet, so the continued
	// Story is a candidate again.
	q.Before = day(4)
	got, err = repo.Nearest(ctx, newer, stories.Vector{Model: model, Values: []float32{1, 0}}, q)
	if err != nil || len(got) != 2 || got[0].StoryID != near || got[1].StoryID != continued {
		t.Errorf("nearest before day 4 = %+v, %v; want near, then continued", got, err)
	}
	// The newer Story is never its own candidate, nor is a Story created after it.
	if got, err := repo.Nearest(ctx, near, stories.Vector{Model: model, Values: []float32{1, 0}}, q); err != nil || len(got) != 0 {
		t.Errorf("nearest for the oldest Story = %+v, %v", got, err)
	}
}

// A continuation verdict is kept once, the first answer wins, and a Story's
// member embeddings are its Articles'.
func TestAContinuationVerdictIsKeptOnce(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewThreadRepo(db)
	a := embedded(t, db, "a", "", model, 1, 0)
	b := embedded(t, db, "b", "", model, 0, 1)
	newer, err := NewStoryRepo(db).Join(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	earlier := story(t, db, "earlier")
	if _, found, err := repo.Verdict(ctx, newer, earlier); err != nil || found {
		t.Fatalf("verdict before save found = %v, %v", found, err)
	}
	if err := repo.SaveVerdict(ctx, newer, earlier, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveVerdict(ctx, newer, earlier, true); err != nil {
		t.Fatal(err)
	}
	if continues, found, err := repo.Verdict(ctx, newer, earlier); err != nil || !found || continues {
		t.Errorf("verdict = %v, %v, %v; want the first, false", continues, found, err)
	}
	vectors, err := repo.MemberEmbeddings(ctx, newer)
	if err != nil || len(vectors) != 2 || vectors[0].Model != model || len(vectors[0].Values) != 2 {
		t.Errorf("member embeddings = %+v, %v", vectors, err)
	}
}
