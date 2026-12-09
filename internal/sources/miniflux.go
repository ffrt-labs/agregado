package sources

import (
	"context"
	"strconv"

	"github.com/felipeafreitas/agregado/internal/miniflux"
)

// MinifluxFeeds lists every Source from Miniflux, the Reader's backend.
type MinifluxFeeds struct{ Client *miniflux.Client }

func (m MinifluxFeeds) Feeds(ctx context.Context) ([]Feed, error) {
	feeds, err := m.Client.Feeds(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Feed, 0, len(feeds))
	for _, f := range feeds {
		out = append(out, Feed{ID: strconv.FormatInt(f.ID, 10), Title: f.Title, FeedURL: f.FeedURL})
	}
	return out, nil
}
