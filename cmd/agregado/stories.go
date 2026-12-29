package main

import (
	"context"

	"github.com/felipeafreitas/agregado/internal/ai"
	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// storyModel adapts the routed model layer to the stories package's Embedder
// and Judge seams. It lives here because ai imports digestartifact, which
// reads Stories: stories itself must not import ai.
type storyModel struct{ provider *ai.CloudflareProvider }

func (m storyModel) Embed(ctx context.Context, text string) (stories.Vector, error) {
	e, err := m.provider.Embed(ctx, text)
	return stories.Vector{Model: e.Model, Values: e.Vector}, err
}

func (m storyModel) Belongs(ctx context.Context, article stories.Report, story []stories.Report) (bool, error) {
	reports := make([]ai.EventReport, len(story))
	for i, r := range story {
		reports[i] = ai.EventReport(r)
	}
	return m.provider.StoryMatch(ctx, ai.EventReport(article), reports)
}

// storyMatcher hands each completed Article to the Story service.
type storyMatcher struct{ service *stories.Service }

func (m storyMatcher) Completed(ctx context.Context, r articleindex.Record) error {
	_, err := m.service.Assign(ctx, stories.Article{ID: r.ID, SourceID: r.SourceID, Title: r.Title, Summary: r.Summary, PublishedAt: r.PublishedAt,
		LinksTo: r.LinksTo, CanonicalURL: r.CanonicalURL})
	return err
}

// goalEmbedder adapts the same layer to the Evening Set, which imports nothing
// of the Digest's.
type goalEmbedder struct{ provider *ai.CloudflareProvider }

func (m goalEmbedder) Embed(ctx context.Context, text string) (eveningset.Vector, error) {
	e, err := m.provider.Embed(ctx, text)
	return eveningset.Vector{Model: e.Model, Values: e.Vector}, err
}
