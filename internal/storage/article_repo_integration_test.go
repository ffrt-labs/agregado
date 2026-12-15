//go:build integration

package storage

import (
	"context"
	"testing"
	"time"
)

// legacyArticle inserts a row in the legacy articles table (000001) with a
// relevance score and the seeded Tech tag.
func legacyArticle(t *testing.T, db *DB, url string, score int, published time.Time) string {
	t.Helper()
	var id string
	if err := db.pool.QueryRow(context.Background(), `
		INSERT INTO articles (external_url, title, relevance_score, published_at) VALUES ($1, $1, $2, $3) RETURNING id`,
		url, score, published).Scan(&id); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `INSERT INTO article_tags (article_id, tag_id) SELECT $1, id FROM tags WHERE slug = 'tech'`, id)
	return id
}

// The legacy article repo reads every column of the newest schema (its
// SELECT * maps each one onto domain.Article) and loads the Tags.
func TestALegacyArticleIsReadWithItsTagsAndMarkedRead(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewArticleRepo(db)
	id := legacyArticle(t, db, "https://example.com/legacy", 4, time.Now().UTC().Add(-time.Hour))

	a, err := repo.GetById(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if a.ExternalURL == nil || *a.ExternalURL != "https://example.com/legacy" || a.RelevanceScore == nil || *a.RelevanceScore != 4 ||
		a.IsRead || len(a.Tags) != 1 || a.Tags[0].Slug != "tech" || a.Tags[0].Color != "#3B82F6" {
		t.Errorf("article = %+v", a)
	}
	if err := repo.MarkRead(ctx, id); err != nil {
		t.Fatal(err)
	}
	if a, err := repo.GetById(ctx, id); err != nil || !a.IsRead || a.ReadAt == nil {
		t.Errorf("after MarkRead = %+v, %v", a, err)
	}
}

func TestUnreadLegacyArticlesAreTheRecentOnesAboveTheScore(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewArticleRepo(db)
	now := time.Now().UTC()
	legacyArticle(t, db, "low", 1, now.Add(-time.Hour))
	high := legacyArticle(t, db, "high", 5, now.Add(-2*time.Hour))
	mid := legacyArticle(t, db, "mid", 3, now.Add(-time.Hour))
	legacyArticle(t, db, "old", 5, now.Add(-72*time.Hour))
	read := legacyArticle(t, db, "read", 5, now.Add(-time.Hour))
	if err := repo.MarkRead(ctx, read); err != nil {
		t.Fatal(err)
	}

	since := now.Add(-24 * time.Hour)
	got, err := repo.FindUnreadSince(ctx, since, 3, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != high || got[1].ID != mid || len(got[0].Tags) != 1 {
		t.Errorf("unread = %+v", got)
	}
	if n, err := repo.CountUnreadSince(ctx, since); err != nil || n != 3 {
		t.Errorf("count = %d, %v; want 3 (low, high, mid)", n, err)
	}
}

func TestEveryTagIsListedAndItsSlugIsACategory(t *testing.T) {
	ctx := context.Background()
	repo := NewTagRepo(migratedDB(t))
	tags, err := repo.FindAll(ctx)
	if err != nil || len(tags) != 8 {
		t.Fatalf("tags = %+v, %v", tags, err)
	}
	slugs, err := repo.CategorySlugs(ctx)
	if err != nil || len(slugs) != 8 || slugs[0] != "business" || slugs[7] != "tech" {
		t.Errorf("slugs = %v, %v", slugs, err)
	}
}
