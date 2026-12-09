package main

import (
	"context"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// editionWriter hands the Digest's Stories to the Write-up builder and
// returns each written Story's lede (#256). It lives here so writeups and
// digestartifact need not import each other.
type editionWriter struct{ builder *writeups.Builder }

func (e editionWriter) WriteUps(ctx context.Context, day time.Time, list []digestartifact.StoryCluster) (map[string]string, error) {
	in := make([]writeups.Story, len(list))
	for i, c := range list {
		in[i] = writeups.Story{ID: c.ID, Members: c.Members}
	}
	written, err := e.builder.Build(ctx, day, in)
	if err != nil {
		return nil, err
	}
	ledes := make(map[string]string, len(written))
	for id, w := range written {
		ledes[id] = w.Lede()
	}
	return ledes, nil
}
