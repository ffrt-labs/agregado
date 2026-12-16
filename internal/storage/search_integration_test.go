//go:build integration

package storage

import (
	"context"
	"testing"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/search"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

func hitIDs(hits []search.Hit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.Kind + ":" + h.ID
	}
	return out
}

// Keyword search finds what reached the reader in a persisted Edition, each
// once at its newest Edition: an Article by its title, and a Story by a
// word only in its Write-up, shown with its frozen headline and lede. An
// Article in no Edition is not found.
func TestKeywordSearchFindsWhatAnEditionShowed(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	strike := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "strike", Title: "Dockers strike in Rotterdam", Score: 3})
	enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "unsent", Title: "Rotterdam harbour unsent", Score: 3})
	c := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "c", Title: "Port reopens", Score: 3})
	d := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "d", Title: "Ships move again", Score: 3})
	storyID, err := NewStoryRepo(db).Join(ctx, c.ID, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	editions := NewDigestArtifactRepo(db)
	for _, e := range []struct {
		d   int
		ids []string
	}{{3, []string{strike.ID}}, {4, nil}, {5, []string{strike.ID}}} {
		if _, _, err := editions.Save(ctx, edition(e.d, "edition", e.ids...)); err != nil {
			t.Fatal(err)
		}
	}
	// Day 4's Edition did not select the Story, but its page is in it.
	if _, err := NewWriteUpRepo(db).SaveWriteUp(ctx, day(4), writeups.WriteUp{StoryID: storyID,
		Summary: [][]writeups.Claim{{{Text: "The walkout ended on Monday. Cranes run again.", Cites: []string{"A1"}}}},
		Sources: []writeups.Source{{ArticleID: c.ID, Title: "Port reopens"}}}); err != nil {
		t.Fatal(err)
	}
	repo := NewSearchRepo(db)

	hits, err := repo.Keyword(ctx, "Rotterdam", 10)
	if err != nil || len(hits) != 1 || hits[0].Kind != search.KindArticle || hits[0].ID != strike.ID {
		t.Fatalf("keyword Rotterdam = %v, %v; want only the Article an Edition showed", hitIDs(hits), err)
	}
	if !hits[0].Date.Equal(day(5)) || hits[0].Title != "title "+strike.ID {
		t.Errorf("article hit = %+v; want its newest Edition (day 5) and that Edition's line", hits[0])
	}

	hits, err = repo.Keyword(ctx, "walkout", 10)
	if err != nil || len(hits) != 1 || hits[0].Kind != search.KindStory || hits[0].ID != storyID {
		t.Fatalf("keyword walkout = %v, %v; want the Story", hitIDs(hits), err)
	}
	if h := hits[0]; !h.Date.Equal(day(4)) || h.Title != "Port reopens" || h.Lede != "The walkout ended on Monday." {
		t.Errorf("story hit = %+v; want day 4, the frozen headline and the lede", h)
	}

	// A member Article's title finds its Story as well as the Article.
	if hits, err := repo.Keyword(ctx, "ships", 10); err != nil || len(hits) != 1 || hits[0].ID != storyID {
		t.Errorf("keyword ships = %v, %v; want the Story", hitIDs(hits), err)
	}
	// What the reader types never fails the query.
	if _, err := repo.Keyword(ctx, `"unbalanced -( OR`, 10); err != nil {
		t.Errorf("keyword with stray syntax: %v", err)
	}
}

// Semantic search compares only vectors of the query's model, nearest
// first; another model's vectors, of another dimension, are never compared.
func TestSemanticSearchComparesOnlyTheQuerysModel(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	near := embedded(t, db, "near", "", model, 1, 0)
	far := embedded(t, db, "far", "", model, 0, 1)
	// An Article embedded by another model, of another dimension.
	other := embedded(t, db, "other", "", "other:model", 1, 0, 0)
	if _, _, err := NewDigestArtifactRepo(db).Save(ctx, edition(3, "three", near.ID, far.ID, other.ID)); err != nil {
		t.Fatal(err)
	}
	hits, err := NewSearchRepo(db).Semantic(ctx, stories.Vector{Model: model, Values: []float32{1, 0.1}}, 10)
	if err != nil || len(hits) != 2 || hits[0].ID != near.ID || hits[1].ID != far.ID {
		t.Fatalf("semantic = %v, %v; want near, then far", hitIDs(hits), err)
	}
	if hits, err := NewSearchRepo(db).Semantic(ctx, stories.Vector{Model: "other:model", Values: []float32{1, 0, 0}}, 1); err != nil || len(hits) != 1 || hits[0].ID != other.ID {
		t.Errorf("semantic on the other model = %v, %v", hitIDs(hits), err)
	}
}

// Read is the opened ones among Article and Story ids; an id that is not a
// uuid matches nothing rather than failing.
func TestReadIsTheOpenedArticlesAndStories(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	opened := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "opened", Title: "opened", Score: 3})
	unopened := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "unopened", Title: "unopened", Score: 3})
	if _, _, err := NewArticleIndexRepo(db).Open(ctx, opened.ID); err != nil {
		t.Fatal(err)
	}
	storyID, err := NewStoryRepo(db).Join(ctx, opened.ID, unopened.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewStoryRepo(db).OpenStory(ctx, storyID); err != nil {
		t.Fatal(err)
	}
	read, err := NewSearchRepo(db).Read(ctx, []string{opened.ID, unopened.ID, storyID, "not-a-uuid"})
	if err != nil || len(read) != 2 || !read[opened.ID] || !read[storyID] {
		t.Errorf("read = %v, %v; want the opened Article and Story", read, err)
	}
}
