package stories

import (
	"context"

	"github.com/felipeafreitas/agregado/internal/ai"
)

// Model adapts the routed model layer to the Embedder and Judge seams.
type Model struct{ Provider *ai.CloudflareProvider }

func (m Model) Embed(ctx context.Context, text string) (Vector, error) {
	e, err := m.Provider.Embed(ctx, text)
	return Vector{Model: e.Model, Values: e.Vector}, err
}

func (m Model) SameEvent(ctx context.Context, a, b Report) (bool, error) {
	return m.Provider.SameEvent(ctx, ai.EventReport(a), ai.EventReport(b))
}
