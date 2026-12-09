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

func (e editionWriter) WriteUps(ctx context.Context, day time.Time, list []digestartifact.StoryCluster) (map[string]digestartifact.Written, error) {
	in := make([]writeups.Story, len(list))
	for i, c := range list {
		in[i] = writeups.Story{ID: c.ID, Members: c.Members}
	}
	written, err := e.builder.Build(ctx, day, in)
	if err != nil {
		return nil, err
	}
	out := make(map[string]digestartifact.Written, len(written))
	for id, w := range written {
		out[id] = digestartifact.Written{Lede: w.Lede(), UpdateTo: updateTo(w.UpdateTo)}
	}
	return out, nil
}

// updateTo is the earlier Story a Write-up continues (#257), nil for none
// or for a link whose date cannot be read.
func updateTo(link *writeups.ThreadLink) *digestartifact.Thread {
	if link == nil {
		return nil
	}
	day, err := time.Parse("2006-01-02", link.Date)
	if err != nil {
		return nil
	}
	return &digestartifact.Thread{StoryID: link.StoryID, Date: day}
}
