//go:build integration

package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
)

// enriched creates an Article and completes its Enrichment.
func enriched(t *testing.T, db *DB, r articleindex.Record) articleindex.Record {
	t.Helper()
	repo := NewArticleIndexRepo(db)
	created, isNew, err := repo.Create(context.Background(), r)
	if err != nil || !isNew {
		t.Fatalf("create %s: new=%v, %v", r.CanonicalURL, isNew, err)
	}
	created.Summary, created.Tags, created.Score, created.Skipped = r.Summary, r.Tags, r.Score, r.Skipped
	if created.Kind == articleindex.KindRoundupIssue {
		err = repo.CompleteIssue(context.Background(), created.ID)
	} else {
		err = repo.Complete(context.Background(), created)
	}
	if err != nil {
		t.Fatalf("complete %s: %v", r.CanonicalURL, err)
	}
	return created
}

func TestAnArticleIsCreatedOncePerCanonicalURL(t *testing.T) {
	ctx := context.Background()
	repo := NewArticleIndexRepo(migratedDB(t))
	published := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	first, isNew, err := repo.Create(ctx, articleindex.Record{
		MinifluxEntryID: 7, SourceID: "12", CanonicalURL: "https://example.com/a", Title: "Strike ends",
		Author: "Ana", PublishedAt: &published,
	})
	if err != nil || !isNew || first.ID == "" || first.Status != articleindex.Processing {
		t.Fatalf("first create = %+v, new=%v, %v", first, isNew, err)
	}
	first.Summary, first.Tags, first.Score = "Dockers ended the strike.", []string{"labour"}, 4
	if err := repo.Complete(ctx, first); err != nil {
		t.Fatal(err)
	}

	again, isNew, err := repo.Create(ctx, articleindex.Record{MinifluxEntryID: 8, CanonicalURL: "https://example.com/a", Title: "Other"})
	if err != nil || isNew {
		t.Fatalf("second create: new=%v, %v", isNew, err)
	}
	if again.ID != first.ID || again.Title != "Strike ends" || again.MinifluxEntryID != 7 || again.SourceID != "12" ||
		again.Author != "Ana" || again.Summary != "Dockers ended the strike." || again.Score != 4 ||
		len(again.Tags) != 1 || again.Tags[0] != "labour" || again.Status != articleindex.Complete ||
		again.Kind != articleindex.KindArticle || again.PublishedAt == nil || !again.PublishedAt.Equal(published) {
		t.Errorf("second create returned %+v, want the stored Article", again)
	}
}

func TestAFailedEnrichmentKeepsItsReasonUntilItCompletes(t *testing.T) {
	ctx := context.Background()
	repo := NewArticleIndexRepo(migratedDB(t))
	r, _, err := repo.Create(ctx, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "https://example.com/f", Title: "F"})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Fail(ctx, r.ID, "model timed out"); err != nil {
		t.Fatal(err)
	}
	got, _, err := repo.Create(ctx, articleindex.Record{CanonicalURL: "https://example.com/f", Title: "F"})
	if err != nil || got.Status != articleindex.Failed || got.FailureReason != "model timed out" {
		t.Fatalf("after Fail: %+v, %v", got, err)
	}
	r.Score = 3
	if err := repo.Complete(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, _, err = repo.Create(ctx, articleindex.Record{CanonicalURL: "https://example.com/f", Title: "F"})
	if err != nil || got.Status != articleindex.Complete || got.FailureReason != "" {
		t.Fatalf("after Complete: %+v, %v", got, err)
	}
}

func TestOnlyTheFirstOpenIsRecorded(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewArticleIndexRepo(db)
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "https://example.com/a", Title: "A", Score: 3})
	url, first, err := repo.Open(ctx, a.ID)
	if err != nil || url != "https://example.com/a" || first.IsZero() {
		t.Fatalf("first open = %q, %v, %v", url, first, err)
	}
	time.Sleep(10 * time.Millisecond)
	_, second, err := repo.Open(ctx, a.ID)
	if err != nil || !second.Equal(first) {
		t.Errorf("second open = %v, %v; want the first open's time %v", second, err, first)
	}
	if _, _, err := repo.Open(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, preferenceexport.ErrNotFound) {
		t.Errorf("open of a missing Article = %v, want ErrNotFound", err)
	}
}

// A Roundup item leads where it links, on its page and through its Open.
func TestARoundupItemLeadsToTheURLItLinksTo(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewArticleIndexRepo(db)
	issue := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "https://news.example/issue-9",
		Title: "Issue 9", Kind: articleindex.KindRoundupIssue})
	item := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "https://news.example/issue-9#1",
		Title: "Port reopens", Kind: articleindex.KindRoundupItem, ParentID: issue.ID, Position: 1,
		LinksTo: "https://outlet.example/port", Score: 4, Tags: []string{"shipping"}})

	page, err := repo.Article(ctx, item.ID)
	if err != nil || page.CanonicalURL != "https://outlet.example/port" || page.Title != "Port reopens" ||
		page.Score != 4 || len(page.Tags) != 1 {
		t.Fatalf("item page = %+v, %v", page, err)
	}
	url, _, err := repo.Open(ctx, item.ID)
	if err != nil || url != "https://outlet.example/port" {
		t.Errorf("item open leads to %q, %v", url, err)
	}
	stored, _, err := repo.Create(ctx, articleindex.Record{CanonicalURL: "https://news.example/issue-9#1"})
	if err != nil || stored.Kind != articleindex.KindRoundupItem || stored.ParentID != issue.ID || stored.Position != 1 {
		t.Errorf("stored item = %+v, %v", stored, err)
	}
}

// The issue itself is only its split's claim: no page and no Open.
func TestARoundupIssueHasNoPageAndNoOpen(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewArticleIndexRepo(db)
	issue := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "https://news.example/issue-9",
		Title: "Issue 9", Kind: articleindex.KindRoundupIssue})
	if page, err := repo.Article(ctx, issue.ID); !errors.Is(err, preferenceexport.ErrNotFound) {
		t.Errorf("the issue has an Article page: %+v, %v", page, err)
	}
	if url, _, err := repo.Open(ctx, issue.ID); !errors.Is(err, preferenceexport.ErrNotFound) {
		t.Errorf("the issue was opened, leading to %q, %v", url, err)
	}
}

func TestAnArticleVoteKeepsItsFirstTimeAndChangesDirection(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	a := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "https://example.com/a", Title: "Strike ends", Score: 3})
	feedback := NewExplicitFeedbackRepo(db)
	first, err := feedback.SetCurrent(ctx, a.ID, "up")
	if err != nil {
		t.Fatal(err)
	}
	again, err := feedback.SetCurrent(ctx, a.ID, "up")
	if err != nil || !again.Equal(first) {
		t.Errorf("repeated vote = %v, %v; want created_at %v", again, err, first)
	}
	flipped, err := feedback.SetCurrent(ctx, a.ID, "down")
	if err != nil || !flipped.Equal(first) {
		t.Errorf("opposite vote = %v, %v; want created_at %v", flipped, err, first)
	}
	page, err := NewArticleIndexRepo(db).Article(ctx, a.ID)
	if err != nil || page.Vote != "down" {
		t.Errorf("page vote = %q, %v; want down", page.Vote, err)
	}
	if title, err := feedback.Title(ctx, a.ID); err != nil || title != "Strike ends" {
		t.Errorf("title = %q, %v", title, err)
	}
	if _, err := feedback.SetCurrent(ctx, a.ID, "sideways"); err == nil {
		t.Error("a vote that is neither up nor down was stored")
	}
}

// Signals are the opened or voted Articles, once each, never a Roundup
// issue, oldest Open first.
func TestArticleSignalsAreEachOpenedOrVotedArticleOnce(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewArticleIndexRepo(db)
	opened := enriched(t, db, articleindex.Record{MinifluxEntryID: 1, CanonicalURL: "https://example.com/opened", Title: "Opened", Score: 3, Tags: []string{"a"}})
	voted := enriched(t, db, articleindex.Record{MinifluxEntryID: 2, CanonicalURL: "https://example.com/voted", Title: "Voted", Score: 3})
	enriched(t, db, articleindex.Record{MinifluxEntryID: 3, CanonicalURL: "https://example.com/ignored", Title: "Ignored", Score: 3})
	issue := enriched(t, db, articleindex.Record{MinifluxEntryID: 4, CanonicalURL: "https://example.com/issue", Title: "Issue", Kind: articleindex.KindRoundupIssue})

	for _, id := range []string{opened.ID, opened.ID, voted.ID} {
		if _, _, err := repo.Open(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	// An issue has no Open to record; one stored anyway is still no signal.
	exec(t, db, `UPDATE article_index SET opened_at = NOW() WHERE id = $1`, issue.ID)
	if _, err := NewExplicitFeedbackRepo(db).SetCurrent(ctx, voted.ID, "up"); err != nil {
		t.Fatal(err)
	}
	signals, err := repo.Signals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 2 || signals[0].ArticleID != opened.ID || signals[1].ArticleID != voted.ID ||
		signals[0].OpenedAt == nil || signals[0].Vote != "" || len(signals[0].Tags) != 1 ||
		signals[1].Vote != "up" {
		t.Errorf("signals = %+v", signals)
	}
}
