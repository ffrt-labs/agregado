package main

import (
	"context"
	"time"

	"github.com/felipeafreitas/agregado/internal/ai"
	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/threads"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// editionWriter hands the Digest's Stories to the Write-up builder and
// returns each written Story's lede (#256). It lives here so writeups and
// digestartifact need not import each other.
type editionWriter struct{ builder *writeups.Builder }

func (e editionWriter) WriteUps(ctx context.Context, day time.Time, list []digestartifact.WindowStory) (map[string]digestartifact.Written, error) {
	in := make([]writeups.Story, len(list))
	for i, c := range list {
		in[i] = writeups.Story{ID: c.ID, Members: c.Members, SeenOn: c.SeenOn}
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

// threadJudge adapts the routed continuation call to the threads package's
// Judge seam; like storyModel, it keeps threads from importing ai.
type threadJudge struct{ provider *ai.CloudflareProvider }

func (j threadJudge) Continues(ctx context.Context, earlier, newer threads.Report) (bool, error) {
	return j.provider.Continues(ctx, ai.ThreadReport(earlier), ai.ThreadReport(newer))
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
