package articleindex

import (
	"context"
	"time"

	"github.com/felipeafreitas/agregado/internal/ai"
	"github.com/felipeafreitas/agregado/internal/happenings"
)

// CloudflareModel adapts the existing cheap-tier provider to the Article Index
// pipeline. It intentionally leaves extraction outside the model boundary.
type CloudflareModel struct {
	provider interface {
		SummarizeArticle(context.Context, string, string) (string, error)
		CategorizeChecked(context.Context, string, string) (string, bool, error)
		ScoreWithPreferences(context.Context, string, string, string) (ai.PreferenceScore, error)
		SplitRoundup(context.Context, string, string) ([]ai.RoundupItem, error)
		ExtractListings(context.Context, string, string, time.Time) (ai.Listings, error)
		SameHappening(context.Context, happenings.Stored, happenings.Happening) (bool, error)
	}
}

func NewCloudflareModel(provider *ai.CloudflareProvider) *CloudflareModel {
	return &CloudflareModel{provider: provider}
}

// Summarize returns the raw structured-claims response; Service validates it.
func (m *CloudflareModel) Summarize(ctx context.Context, title, content string) (string, error) {
	return m.provider.SummarizeArticle(ctx, title, content)
}
func (m *CloudflareModel) Categorize(ctx context.Context, title, content string) (string, bool, error) {
	return m.provider.CategorizeChecked(ctx, title, content)
}
func (m *CloudflareModel) Score(ctx context.Context, title, content, preferences string) (ai.PreferenceScore, error) {
	return m.provider.ScoreWithPreferences(ctx, title, content, preferences)
}

// SplitRoundup returns the model's items unchecked; Service validates them.
func (m *CloudflareModel) SplitRoundup(ctx context.Context, title, content string) ([]RoundupItem, error) {
	found, err := m.provider.SplitRoundup(ctx, title, content)
	items := make([]RoundupItem, len(found))
	for i, f := range found {
		items[i] = RoundupItem(f)
	}
	return items, err
}

// ExtractListings returns the model's entries unchecked; Service checks them.
func (m *CloudflareModel) ExtractListings(ctx context.Context, title, content string, published time.Time) (Listings, error) {
	found, err := m.provider.ExtractListings(ctx, title, content, published)
	out := Listings{PeriodStart: found.Period.Start, PeriodEnd: found.Period.End}
	for _, e := range found.Entries {
		out.Entries = append(out.Entries, ListingsEntry(e))
	}
	return out, err
}

// SameHappening asks whether entry announces a stored Happening again.
func (m *CloudflareModel) SameHappening(ctx context.Context, stored happenings.Stored, entry happenings.Happening) (bool, error) {
	return m.provider.SameHappening(ctx, stored, entry)
}
