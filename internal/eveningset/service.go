package eveningset

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/karakeep"
)

const (
	// buildBudget bounds one build, all of Karakeep and the models included.
	buildBudget = time.Minute
	// pickBudget is how much of that goes to reading the Bookmarks to offer.
	pickBudget = 30 * time.Second
	// severalUnreadable failures, with no Bookmark read, mean that Karakeep is
	// down. Fewer are left out, and after maxUnreadable no more are tried.
	severalUnreadable = 3
	maxUnreadable     = 20
	// maxPages bounds what is read of the Pile: 2,000 Bookmarks.
	maxPages = 20
)

// Bookmarker is Karakeep, as internal/karakeep.Client answers.
type Bookmarker interface {
	Unarchived(ctx context.Context, cursor string) (karakeep.Page, error)
	Bookmark(ctx context.Context, id string) (karakeep.Bookmark, error)
	Archive(ctx context.Context, id string) error
}

// Goals are the reader's Goals.
type Goals interface {
	Goals(ctx context.Context) (goals.List, error)
}

// Wanted is what a set still has room for.
type Wanted struct {
	// Free is how many Discoveries fit, 1 or 2.
	Free  int
	Goals goals.List
	// Saved is the URL of every Bookmark in the Pile: an Article already
	// saved is no Discovery.
	Saved []string
}

// Discoveries finds Articles for the free places, best first. The set uses
// their Ref, Title, URL, Why, GoalID, Goal and Source. Asking stores nothing: what was
// offered is in evening_set_items. An error leaves the places free.
type Discoveries interface {
	Discover(ctx context.Context, wanted Wanted) ([]Item, error)
}

// Config is what a Service works with.
type Config struct {
	// Bookmarks is nil when Karakeep is not configured.
	Bookmarks Bookmarker
	Store     Store
	Goals     Goals
	// Matcher may be nil: no Bookmark then matches a Goal.
	Matcher Matcher
	// MatchBudget is how long a build waits for matching, in all. The calls it
	// made go on without it.
	MatchBudget time.Duration
	// Opens may be nil. An earlier time than OpensAt opens the set earlier.
	Opens func(ctx context.Context, now time.Time) (TimeOfDay, error)
	// Discoveries may be nil: free places then stay free.
	Discoveries Discoveries
}

// Service builds each evening's set and records what is done with it.
type Service struct {
	Config
	// building keeps a second build from doing the same work again.
	building sync.Mutex
	// polling is held while a poll's calls are made, background has those and
	// a build's.
	polling    sync.Mutex
	background running

	restMu    sync.Mutex
	restUntil time.Time
}

func New(c Config) *Service {
	c.MatchBudget = cmp.Or(c.MatchBudget, defaultMatchBudget)
	return &Service{Config: c}
}

// Status is what there is to say about tonight.
type Status string

const (
	// NotSetUp: Karakeep is not configured.
	NotSetUp Status = "not set up"
	// TooEarly: tonight's set is not built before Tonight.Opens.
	TooEarly Status = "too early"
	// Empty: nothing to offer, so far.
	Empty Status = "empty"
	// Ready: there is a set. Its items may all be Done or Skipped.
	Ready Status = "ready"
)

// Tonight is the evening at one moment.
type Tonight struct {
	Status  Status
	Evening time.Time
	// Opens is when its set can be built.
	Opens time.Time
	// Set is there when Ready.
	Set Set
}

// Tonight gives the evening's set, building it if it can be and is not there
// yet. It is ErrUnavailable when that needs Karakeep and Karakeep is down. It
// does not count as opening the set (Shown).
func (s *Service) Tonight(ctx context.Context, now time.Time) (Tonight, error) {
	tonight := Tonight{Status: NotSetUp, Evening: Evening(now)}
	if s.Bookmarks == nil {
		return tonight, nil
	}
	asked := OpensAt
	if s.Opens != nil {
		var err error
		if asked, err = s.Opens(ctx, now); err != nil {
			return tonight, err
		}
	}
	tonight.Opens = opensAt(tonight.Evening, asked)
	set, found, err := s.Store.Set(ctx, tonight.Evening)
	if err != nil {
		return tonight, err
	}
	if !found {
		if now.Before(tonight.Opens) {
			tonight.Status = TooEarly
			return tonight, nil
		}
		// Whoever asked may leave: the next one finds it built.
		buildCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), buildBudget)
		defer cancel()
		set, err = s.build(buildCtx, tonight.Evening, now)
		if errors.Is(err, karakeep.ErrNotConfigured) {
			return tonight, nil
		}
		if err != nil {
			return tonight, err
		}
	}
	tonight.Set, tonight.Status = set, Ready
	if len(set.Items) == 0 {
		tonight.Status = Empty
	}
	return tonight, nil
}

// build makes and stores the evening's set, or returns the one stored since.
// With nothing to offer it stores none.
func (s *Service) build(ctx context.Context, evening, now time.Time) (Set, error) {
	s.building.Lock()
	defer s.building.Unlock()
	if set, found, err := s.Store.Set(ctx, evening); found || err != nil {
		return set, err
	}

	undone := s.archiveDone(ctx, now)
	pile, err := s.pile(ctx)
	if err != nil {
		return Set{}, err
	}
	// Done, though Karakeep does not know yet.
	pile = without(pile, undone)
	// Before the launch is stored, so that what is there then is never taken
	// for saved again.
	seen := map[string][]string{}
	for _, b := range pile {
		seen[b.ID] = markers(b.Note)
	}
	if err := s.Store.Saw(ctx, seen, now); err != nil {
		return Set{}, err
	}
	launch, err := s.Store.Launch(ctx, now)
	if err != nil {
		return Set{}, err
	}
	list, err := s.Goals.Goals(ctx)
	if err != nil {
		return Set{}, err
	}
	pasts, err := s.Store.Pasts(ctx)
	if err != nil {
		return Set{}, err
	}
	matches, err := s.matches(ctx, pile, pasts, list, launch, now)
	if err != nil {
		return Set{}, err
	}
	matching := s.Matcher != nil && len(list.Active()) > 0
	var candidates []candidate
	for _, b := range pile {
		match, asked := matches[b.ID]
		known := asked && match.Answered()
		c := candidate{Bookmark: b, GoalUnknown: matching && !known}
		if i := slices.IndexFunc(list, func(g goals.Goal) bool { return known && g.Active && g.ID == match.GoalID }); i >= 0 {
			c.Goal = &list[i]
		}
		candidates = append(candidates, c)
	}
	offer, expired := eligible(candidates, pasts, launch, now)
	if err := s.Store.Expire(ctx, expired, now); err != nil {
		return Set{}, err
	}

	set := Set{Evening: evening, BuiltAt: now}
	if set.Items, err = s.pick(ctx, offer); err != nil {
		return Set{}, err
	}
	wanted := Wanted{Free: min(MaxDiscoveries, MaxItems-len(set.Items)), Goals: list}
	for _, b := range pile {
		if b.URL != "" {
			wanted.Saved = append(wanted.Saved, b.URL)
		}
	}
	set.Items = append(slices.Clip(set.Items), s.discover(ctx, wanted)...)
	for i := range set.Items {
		set.Items[i].Position = i + 1
	}
	if len(set.Items) == 0 {
		return set, nil
	}
	if err := s.Store.Save(ctx, set); err != nil {
		return Set{}, err
	}
	// As stored: another process may have been first.
	stored, _, err := s.Store.Set(ctx, evening)
	return stored, err
}

// matches are the answers a build has: those there are, and what the model says
// in time of the few that tonight's set could offer and nobody asked about yet.
func (s *Service) matches(ctx context.Context, pile []karakeep.Bookmark, pasts map[string]Past, list goals.List, launch, now time.Time) (map[string]Match, error) {
	active, version := list.Active(), list.Version()
	if s.Matcher == nil || len(active) == 0 {
		return nil, nil
	}
	known, err := s.Store.Matches(ctx, version)
	if err != nil {
		return nil, err
	}
	unasked := slices.DeleteFunc(questions(pile, known, pasts, active, launch, now), func(q question) bool { return q.expired })
	if len(unasked) == 0 {
		return known, nil
	}
	if err := s.matchForBuild(ctx, unasked, active, version, known, now); err != nil {
		return nil, err
	}
	return s.Store.Matches(ctx, version)
}

// without is pile less the Bookmarks in done, which Karakeep does not know are
// read.
func without(pile []karakeep.Bookmark, done map[string]time.Time) []karakeep.Bookmark {
	return slices.DeleteFunc(pile, func(b karakeep.Bookmark) bool { _, is := done[b.ID]; return is })
}

// pile lists every Bookmark not archived, newest first.
func (s *Service) pile(ctx context.Context) ([]karakeep.Bookmark, error) {
	var all []karakeep.Bookmark
	cursor := ""
	for range maxPages {
		page, err := s.Bookmarks.Unarchived(ctx, cursor)
		if err != nil {
			return nil, unavailable(err)
		}
		all = append(all, page.Bookmarks...)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	slices.SortStableFunc(all, func(a, b karakeep.Bookmark) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return all, nil
}

// pick takes the first MaxItems candidates there is something to read of,
// those matching a Goal first, and one of them at most that was brought back. It
// reads each one's copy for its length. One that cannot be read is left out, and
// the next takes its place, unless Karakeep looks down: then it is ErrUnavailable.
func (s *Service) pick(ctx context.Context, offer []candidate) ([]Item, error) {
	ordered := slices.Clone(offer)
	slices.SortStableFunc(ordered, func(a, b candidate) int {
		return cmp.Compare(b2i(a.Goal == nil), b2i(b.Goal == nil))
	})
	reading, cancel := context.WithTimeout(ctx, pickBudget)
	defer cancel()
	var items []Item
	broughtBack := false
	read, unreadable := 0, 0
	for _, c := range ordered {
		if len(items) == MaxItems || unreadable == maxUnreadable || reading.Err() != nil {
			break
		}
		if c.BroughtBack && broughtBack {
			continue
		}
		b, err := s.Bookmarks.Bookmark(reading, c.Bookmark.ID)
		if errors.Is(err, karakeep.ErrNotFound) {
			continue // deleted a moment ago
		}
		if errors.Is(err, karakeep.ErrDown) {
			return nil, unavailable(err)
		}
		if err != nil {
			unreadable++
			continue
		}
		read++
		item := Item{Kind: Bookmark, Ref: b.ID, URL: webURL(b.URL), Why: why(b.Note), Minutes: Readable(b.UntrustedHTML, b.URL).Minutes, BroughtBack: c.BroughtBack}
		if item.URL == "" && item.Minutes == 0 {
			continue
		}
		item.Title = cmp.Or(strings.TrimSpace(b.Title), item.Host(), "Untitled")
		if c.Goal != nil {
			item.GoalID, item.Goal = c.Goal.ID, c.Goal.Title
		}
		items = append(items, item)
		broughtBack = broughtBack || c.BroughtBack
	}
	if unreadable >= severalUnreadable && read == 0 {
		return nil, unavailable(karakeep.ErrUnavailable)
	}
	if unreadable > 0 {
		slog.WarnContext(ctx, "evening set: some Bookmarks could not be read and are left out tonight", "component", "eveningset", "count", unreadable)
	}
	return items, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Service) discover(ctx context.Context, wanted Wanted) []Item {
	if s.Discoveries == nil || wanted.Free == 0 {
		return nil
	}
	found, err := s.Discoveries.Discover(ctx, wanted)
	if err != nil {
		slog.WarnContext(ctx, "evening set: no Discoveries tonight", "component", "eveningset", "err", err)
		return nil
	}
	var items []Item
	for _, d := range found[:min(len(found), wanted.Free)] {
		items = append(items, Item{Kind: Discovery, Ref: d.Ref, Title: d.Title, URL: webURL(d.URL), Why: d.Why, GoalID: d.GoalID, Goal: d.Goal, Source: d.Source})
	}
	return items
}

// Copies reads the copies of the items still waiting, by position. An item
// without one is absent: Karakeep has none, or the Bookmark is gone. One that
// could not be read is Failed. It is ErrUnavailable, with the copies it did get,
// when that was Karakeep's doing: it is down, or none could be read.
func (s *Service) Copies(ctx context.Context, set Set) (map[int]Copy, error) {
	copies := map[int]Copy{}
	if s.Bookmarks == nil {
		return copies, nil
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	down, read, failed := false, 0, 0
	for _, item := range set.Waiting() {
		if item.Kind != Bookmark {
			continue
		}
		wg.Go(func() {
			b, err := s.Bookmarks.Bookmark(ctx, item.Ref)
			readable := Readable(b.UntrustedHTML, b.URL)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil && !errors.Is(err, karakeep.ErrNotFound):
				failed++
				down = down || errors.Is(err, karakeep.ErrDown)
				copies[item.Position] = Copy{Failed: true}
				return
			case readable.Minutes > 0:
				copies[item.Position] = readable
			}
			read++
		})
	}
	wg.Wait()
	if down || failed > 0 && read == 0 {
		return copies, unavailable(karakeep.ErrUnavailable)
	}
	return copies, nil
}

// Shown records that the page showed the set: the evening was opened.
func (s *Service) Shown(ctx context.Context, set Set, now time.Time) error {
	if set.OpenedAt != nil {
		return nil
	}
	return s.Store.Opened(ctx, set.Evening, now)
}

// Act records what the reader did with an item of any evening's set, or is
// ErrNoItem. Done succeeds with Karakeep down: the Bookmark is then archived
// with a later Done, or before the next set is built.
func (s *Service) Act(ctx context.Context, id ItemID, action Action, now time.Time) error {
	if err := s.Store.Act(ctx, id, action, now); err != nil {
		return err
	}
	if action == Done && s.Bookmarks != nil {
		s.archiveDone(ctx, now)
	}
	return nil
}

// archiveDone archives in Karakeep what is Done and not archived yet, and
// returns the Bookmarks for which that still did not work.
func (s *Service) archiveDone(ctx context.Context, now time.Time) map[string]time.Time {
	done, err := s.Store.ToArchive(ctx)
	if err != nil {
		slog.WarnContext(ctx, "evening set: reading what to archive failed", "component", "eveningset", "err", err)
		return nil
	}
	if len(done) == 0 {
		return nil
	}
	pasts, err := s.Store.Pasts(ctx)
	if err != nil {
		slog.WarnContext(ctx, "evening set: reading what to archive failed", "component", "eveningset", "err", err)
		return done
	}
	for _, id := range slices.Sorted(maps.Keys(done)) {
		if err := s.archive(ctx, id, pasts[id], done[id]); err != nil {
			slog.WarnContext(ctx, "evening set: archiving failed, will try again", "component", "eveningset", "waiting", len(done))
			return done // the rest would wait for the same timeout
		}
		delete(done, id)
		if err := s.Store.Archived(ctx, id, now); err != nil {
			slog.WarnContext(ctx, "evening set: recording an archived Bookmark failed", "component", "eveningset", "err", err)
		}
	}
	return nil
}

// archive archives a Bookmark, unless it was saved again since the set it is
// Done in was built: then it stays in the Pile, to come back. One that is gone
// needs nothing.
func (s *Service) archive(ctx context.Context, id string, past Past, built time.Time) error {
	b, err := s.Bookmarks.Bookmark(ctx, id)
	if err == nil {
		for _, m := range markers(b.Note) {
			if at, seen := past.Seen[m]; !seen || at.After(built) {
				return nil
			}
		}
		err = s.Bookmarks.Archive(ctx, id)
	}
	if errors.Is(err, karakeep.ErrNotFound) {
		return nil
	}
	return err
}

// unavailable is ErrUnavailable in place of a Karakeep error, whose text can
// name the private host.
func unavailable(err error) error {
	if errors.Is(err, karakeep.ErrNotConfigured) {
		return err
	}
	return evidence.WithCause(ErrUnavailable, evidence.Dependency)
}

// webURL is raw if it is an http or https address, else "".
func webURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return u.String()
}
