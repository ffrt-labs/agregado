package eveningset

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/felipeafreitas/agregado/internal/goals"
)

// What makes an Article a Discovery, from what the Article Index already
// holds. With nothing that good there are fewer Discoveries, never worse ones.
const (
	// FittingMinScore is "scored well", for the one that fits a Goal. 3 is
	// "worth reading" and already the Digest's floor, so well is above it.
	FittingMinScore = 4
	// SurpriseMinScore is what a surprise needs. The Score follows
	// PREFERENCES.md, so what is outside the usual topics seldom gets a 4;
	// below 3 the scorer itself says it is not worth reading.
	SurpriseMinScore = 3
	// MaxGoalDistance is the cosine distance within which an Article fits a
	// Goal. It is the one Stories and Threads are looked up within, where a
	// model then judges; here nothing does, and a Goal is a short text, which
	// lies farther from an Article than another Article would. So it is
	// strict: a Goal can go without a Discovery. It has not been tuned on real
	// Goals yet, and depends on the embedding model.
	MaxGoalDistance = 0.45
	// UsualTopics is how many tags are the usual topics: those most often
	// opened or voted up. There are eight tags and an Article has one, so with
	// more than three little would be left to surprise. Tags that tie for the
	// last place are all usual. Before anything was opened no topic is usual,
	// and so none is a surprise.
	UsualTopics = 3
	// UsualTopicsWindow is how far back they are read: long enough for a quiet
	// month, short enough to follow a change of interest.
	UsualTopicsWindow = 90 * 24 * time.Hour
	// DiscoveryWindow is how old, since its Enrichment, a Discovery can be:
	// two weeks of what was passed over to choose from, and not yet stale.
	DiscoveryWindow = 14 * 24 * time.Hour

	// embedBudget is how long a build waits for the Goals' vectors, in all.
	embedBudget = 10 * time.Second
)

// Vector is an embedding and the model that made it. Only those of one model
// can be compared.
type Vector struct {
	Model  string
	Values []float32
}

// Embedder embeds a Goal. The Articles have their vectors already.
type Embedder interface {
	Embed(ctx context.Context, text string) (Vector, error)
}

// PassedOver is an Article no Digest showed, and none will.
type PassedOver struct {
	ID, Title string
	// URL is where it is read: the page a Roundup's item links to.
	URL string
	// Source names the Source that brought it, the Roundup for its item.
	Source string
	// Distance is how far it is from the Goal asked about.
	Distance float64
}

// PassedOverArticles is the Article Index (storage.DiscoveryRepo). It answers
// only with Articles whose turn in the Digest is over, that are in no Story,
// that were never opened, voted on, Skipped or in an Evening Set before, and
// whose page is none of exclude.
type PassedOverArticles interface {
	// Fitting is the nearest to a Goal, within MaxGoalDistance, of those that
	// scored FittingMinScore.
	Fitting(ctx context.Context, goal Vector, exclude []string) (PassedOver, bool, error)
	// Surprise is the best of the Roundups' items outside the usual topics
	// that scored SurpriseMinScore.
	Surprise(ctx context.Context, exclude []string) (PassedOver, bool, error)
}

// Finder finds the Discoveries: at most one that fits an active Goal, then at
// most one surprise. It asks no model about an Article.
type Finder struct {
	Articles PassedOverArticles
	// Embedder may be nil: no Article then fits a Goal.
	Embedder Embedder
}

var _ Discoveries = Finder{}

// Discover is an error only when it leaves nothing to offer.
func (f Finder) Discover(ctx context.Context, wanted Wanted) ([]Item, error) {
	var items []Item
	exclude := slices.Clone(wanted.Saved)
	fitting, fittingErr := f.fitting(ctx, wanted.Goals.Active(), exclude)
	if fitting != nil {
		items = append(items, *fitting)
		exclude = append(exclude, fitting.URL)
	}
	var surpriseErr error
	if len(items) < wanted.Free {
		surprise, found, err := f.Articles.Surprise(ctx, exclude)
		if surpriseErr = err; err == nil && found {
			items = append(items, surprise.item())
		}
	}
	err := errors.Join(fittingErr, surpriseErr)
	if err != nil && len(items) > 0 {
		slog.WarnContext(ctx, "evening set: finding one of the Discoveries failed", "component", "eveningset", "err", err)
		err = nil
	}
	return items, err
}

// fitting is the Article nearest to any of the active Goals, nil for none.
func (f Finder) fitting(ctx context.Context, active goals.List, exclude []string) (*Item, error) {
	if f.Embedder == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, embedBudget)
	defer cancel()
	var best *Item
	nearest := 0.0
	for _, g := range active {
		vector, err := f.Embedder.Embed(ctx, g.Title+"\n"+g.Why)
		if err != nil {
			return best, fmt.Errorf("embed a Goal: %w", err)
		}
		article, found, err := f.Articles.Fitting(ctx, vector, exclude)
		if err != nil {
			return best, fmt.Errorf("find an Article for a Goal: %w", err)
		}
		if found && (best == nil || article.Distance < nearest) {
			item := article.item()
			item.GoalID, item.Goal = g.ID, g.Title
			best, nearest = &item, article.Distance
		}
	}
	return best, nil
}

func (a PassedOver) item() Item {
	return Item{Kind: Discovery, Ref: a.ID, Title: a.Title, URL: a.URL, Source: a.Source}
}
