package eveningset

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/karakeep"
)

const (
	// MaxMatchCallsPerDay is matching's share of Workers AI's free 10,000
	// neurons a day, which the Digest needs first. A call costs about 8 on the
	// default model, so this is some 3% of them. A Bookmark not reached is
	// unmatched tonight and asked about another day, the newest first.
	MaxMatchCallsPerDay = 40
	// MaxExtract is how much of a Bookmark's text a call reads, in bytes.
	MaxExtract = 600

	defaultMatchBudget = 10 * time.Second
	matchesAtOnce      = 4
	// maxMatchFailures ends a build's matching: the model is down or out of
	// quota. One answer that can't be used doesn't.
	maxMatchFailures = 3
)

// Matcher asks a cheap model which of the active Goals a Bookmark serves, 0
// for none. extract is a few lines of its text, or "".
type Matcher interface {
	MatchGoal(ctx context.Context, title, extract string, active goals.List) (int64, error)
}

// match gives each Bookmark's Goal, 0 or absent for none, asking at most once
// per Bookmark and version of the Goals. Only the database can make it fail:
// what the model could not say in time is asked another day.
func (s *Service) match(ctx context.Context, pile []karakeep.Bookmark, list goals.List, now time.Time) (map[string]int64, error) {
	active, version := list.Active(), list.Version()
	if s.Matcher == nil || len(active) == 0 {
		return nil, nil
	}
	stored, err := s.Store.Matches(ctx, version)
	if err != nil {
		return nil, err
	}
	matches := make(map[string]int64, len(pile))
	asking, stop := context.WithTimeout(ctx, s.MatchBudget)
	defer stop()
	// Workers AI counts its days in UTC.
	day := now.UTC().Truncate(24 * time.Hour)

	var mu sync.Mutex
	failures := 0
	failed := func(what string, err error) {
		mu.Lock()
		defer mu.Unlock()
		if failures++; failures == maxMatchFailures {
			stop()
		}
		slog.WarnContext(ctx, "evening set: "+what+" failed; the Bookmark is asked about another day", "component", "eveningset", "err", err)
	}
	ask := func(b karakeep.Bookmark) {
		title, extract := s.subject(asking, b)
		if title == "" && extract == "" {
			return // not crawled yet
		}
		if ok, err := s.Store.TakeMatchCall(asking, day, MaxMatchCallsPerDay); err != nil || !ok {
			if err != nil && asking.Err() == nil {
				failed("counting matching calls", err)
			}
			stop()
			return
		}
		goal, err := s.Matcher.MatchGoal(asking, title, extract, active)
		if err != nil {
			if asking.Err() == nil {
				failed("matching a Bookmark to the Goals", err)
			}
			return
		}
		if err := s.Store.SaveMatch(ctx, version, b.ID, goal); err != nil {
			failed("storing a match", err)
		}
		mu.Lock()
		defer mu.Unlock()
		matches[b.ID] = goal
	}

	var wg sync.WaitGroup
	places := make(chan struct{}, matchesAtOnce)
	for _, b := range pile {
		if goal, known := stored[b.ID]; known {
			mu.Lock()
			matches[b.ID] = goal
			mu.Unlock()
			continue
		}
		places <- struct{}{}
		if asking.Err() != nil {
			<-places
			continue // the rest may be stored
		}
		wg.Go(func() {
			defer func() { <-places }()
			ask(b)
		})
	}
	wg.Wait()
	return matches, nil
}

// subject is what the model reads of a Bookmark: its title, and its page's
// description or else the start of its copy.
func (s *Service) subject(ctx context.Context, b karakeep.Bookmark) (title, extract string) {
	extract = strings.Join(strings.Fields(b.Description), " ")
	if extract == "" {
		if full, err := s.Bookmarks.Bookmark(ctx, b.ID); err == nil {
			extract = text(string(Readable(full.UntrustedHTML, "").HTML))
		}
	}
	if len(extract) > MaxExtract {
		extract = strings.ToValidUTF8(extract[:MaxExtract], "")
	}
	return strings.TrimSpace(b.Title), extract
}
