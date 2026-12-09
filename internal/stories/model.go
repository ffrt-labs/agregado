package stories

import (
	"context"

	"github.com/felipeafreitas/agregado/internal/ai"
	"github.com/felipeafreitas/agregado/internal/articleindex"
)

// Completed places a newly enriched Article (articleindex.Completed).
func (s *Service) Completed(ctx context.Context, r articleindex.Record) error {
	_, err := s.Assign(ctx, Article{ID: r.ID, SourceID: r.SourceID, Title: r.Title, Summary: r.Summary, PublishedAt: r.PublishedAt})
	return err
}

// Model adapts the routed model layer to the Embedder and Judge seams.
type Model struct{ Provider *ai.CloudflareProvider }

func (m Model) Embed(ctx context.Context, text string) (Vector, error) {
	e, err := m.Provider.Embed(ctx, text)
	return Vector{Model: e.Model, Values: e.Vector}, err
}

func (m Model) SameEvent(ctx context.Context, a, b Report) (bool, error) {
	return m.Provider.SameEvent(ctx, ai.EventReport(a), ai.EventReport(b))
}
