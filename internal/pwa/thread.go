package pwa

import (
	"context"
	"log/slog"
	"net/url"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// Threads reads a Story's Thread (#257, CONTEXT.md: Thread): the earlier
// Stories it continues, newest first, each with its Write-up in its newest
// Edition before before (any Edition when before is zero).
type Threads interface {
	Thread(ctx context.Context, storyID string, before time.Time) ([]writeups.Previous, error)
}

// threadView is one earlier Story of a Thread: its page in its Edition,
// that Edition's date and the Write-up's first line.
type threadView struct {
	Href, Date, Line string
}

// thread is the Story's Thread as of the Edition of before. A Story in no
// Thread, or one that cannot be read, has none: the page still shows.
func (a *App) thread(ctx context.Context, id string, before time.Time) []threadView {
	if a.Threads == nil {
		return nil
	}
	entries, err := a.Threads.Thread(ctx, id, before)
	if err != nil {
		slog.Warn("pwa: load the Thread failed", "component", "pwa", "story_id", id, "err", err)
		return nil
	}
	out := make([]threadView, 0, len(entries))
	for _, e := range entries {
		line := e.WriteUp.Lede()
		if line == "" && len(e.WriteUp.Sources) > 0 {
			line = e.WriteUp.Sources[0].Title
		}
		out = append(out, threadView{Href: digestartifact.EditionStoryPath(e.Date, e.StoryID), Date: e.Date.Format("January 2, 2006"), Line: line})
	}
	return out
}

// pagePath is an absolute Digest link's path, so the PWA links stay on the
// host it is served from.
func pagePath(link string) string {
	if u, err := url.Parse(link); err == nil && u.Path != "" {
		return u.Path
	}
	return link
}
