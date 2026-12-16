package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/felipeafreitas/agregado/internal/ai"
	"github.com/felipeafreitas/agregado/internal/seed"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// make seed's Outlet fixtures form Stories on the fake provider (#271): the
// three reports of the heating law become one Story, the two of the ECB
// another, and the Louvre's single report none.
func TestSeedOutletsFormStoriesOnTheFake(t *testing.T) {
	set, err := seed.Load("../../internal/ingestion/email/testdata/newsletters")
	if err != nil {
		t.Fatal(err)
	}
	outlet := map[string]bool{}
	for _, s := range set.Sources {
		outlet[s.ID] = s.Type == sources.Outlet
	}
	router, err := ai.NewRouter(ai.RouterConfig{Chat: "fake:chat", Embedding: "fake:embed"})
	if err != nil {
		t.Fatal(err)
	}
	provider := ai.NewCloudflareProvider("", "", "", 0, 0, nil, ai.WithRouter(router))
	store := newVectorStore()
	service := stories.NewService(store, storyModel{provider}, storyModel{provider}, stories.Config{})
	ctx := context.Background()

	byTitle := map[string][]string{}
	for i, e := range set.Entries {
		if !outlet[e.SourceID] {
			continue
		}
		summary, err := provider.SummarizeArticle(ctx, e.Title, e.Content)
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("a-%d", i)
		a := stories.Article{ID: id, SourceID: e.SourceID, Title: e.Title, Summary: summary}
		store.articles[id] = a
		if _, err := service.Assign(ctx, a); err != nil {
			t.Fatal(err)
		}
		byTitle[e.Title] = append(byTitle[e.Title], id)
	}

	for _, title := range []string{"Bundestag passes the heating law", "European Central Bank holds interest rates steady"} {
		ids := byTitle[title]
		story := store.story[ids[0]]
		for _, id := range ids {
			if story == "" || store.story[id] != story {
				t.Errorf("%q: stories %v; want all %d reports in one Story", title, store.story, len(ids))
				break
			}
		}
	}
	if s := store.story[byTitle["Bundestag passes the heating law"][0]]; s == store.story[byTitle["European Central Bank holds interest rates steady"][0]] {
		t.Errorf("the heating law and the ECB share Story %q; want two Stories", s)
	}
	if s := store.story[byTitle["Louvre reopens its restored Egyptian gallery"][0]]; s != "" {
		t.Errorf("the Louvre's single report is in Story %q; want none", s)
	}
}
