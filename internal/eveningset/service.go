package eveningset

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/url"
	"regexp"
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
	// maxPages bounds what is read of the Pile: 2,000 Bookmarks.
	maxPages = 20
)

// Library is Karakeep, as internal/karakeep.Client answers.
type Library interface {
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
	Evening, Now time.Time
	// Free is how many Discoveries fit, 1 or 2.
	Free  int
	Goals goals.List
	// Bookmarks are tonight's. Saved is the URL of every Bookmark in the
	// Pile: an Article already saved is no Discovery.
	Bookmarks []Item
	Saved     []string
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
	Bookmarks Library
	Store     Store
	Goals     Goals
	// Matcher may be nil: no Bookmark then matches a Goal.
	Matcher Matcher
	// MatchBudget is how long a build waits for matching, in all.
	MatchBudget time.Duration
	// Opens may be nil. An earlier time than OpensAt opens the set earlier.
	Opens func(ctx context.Context) (TimeOfDay, error)
	// Discoveries may be nil: free places then stay free.
	Discoveries Discoveries
}

// Service builds each evening's set and records what is done with it.
type Service struct {
	Config
	// building keeps a second build from asking the models the same again.
	building sync.Mutex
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
		if asked, err = s.Opens(ctx); err != nil {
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
	pile = slices.DeleteFunc(pile, func(b karakeep.Bookmark) bool { return slices.Contains(undone, b.ID) })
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
	matches, err := s.match(ctx, pile, list, now)
	if err != nil {
		return Set{}, err
	}
	matching := s.Matcher != nil && len(list.Active()) > 0
	var candidates []candidate
	for _, b := range pile {
		goal, known := matches[b.ID]
		c := candidate{Bookmark: b, GoalUnknown: matching && !known}
		if i := slices.IndexFunc(list, func(g goals.Goal) bool { return g.Active && g.ID == goal }); i >= 0 {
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
	wanted := Wanted{Evening: evening, Now: now, Free: min(MaxDiscoveries, MaxItems-len(set.Items)), Goals: list, Bookmarks: set.Items}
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
// those matching a Goal first. It reads each one's copy for its length.
func (s *Service) pick(ctx context.Context, offer []candidate) ([]Item, error) {
	ordered := slices.Clone(offer)
	slices.SortStableFunc(ordered, func(a, b candidate) int {
		return cmp.Compare(b2i(a.Goal == nil), b2i(b.Goal == nil))
	})
	var items []Item
	for _, c := range ordered {
		if len(items) == MaxItems {
			break
		}
		b, err := s.Bookmarks.Bookmark(ctx, c.Bookmark.ID)
		if errors.Is(err, karakeep.ErrNotFound) {
			continue // deleted a moment ago
		}
		if err != nil {
			return nil, unavailable(err)
		}
		item := Item{Kind: Bookmark, Ref: b.ID, URL: webURL(b.URL), Why: why(b.Note), Minutes: Readable(b.UntrustedHTML, b.URL).Minutes, BroughtBack: c.BroughtBack}
		if item.URL == "" && item.Minutes == 0 {
			continue
		}
		item.Title = cmp.Or(strings.TrimSpace(b.Title), item.Host(), "Untitled")
		if c.Goal != nil {
			item.GoalID, item.Goal = c.Goal.ID, c.Goal.Title
		}
		items = append(items, item)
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
// without one is absent: Karakeep has none, or the Bookmark is gone. It is
// ErrUnavailable, with the copies it did get, when Karakeep did not answer.
func (s *Service) Copies(ctx context.Context, set Set) (map[int]Copy, error) {
	copies := map[int]Copy{}
	if s.Bookmarks == nil {
		return copies, nil
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var failed error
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
				failed = unavailable(err)
			case readable.Minutes > 0:
				copies[item.Position] = readable
			}
		})
	}
	wg.Wait()
	return copies, failed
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
func (s *Service) Act(ctx context.Context, evening time.Time, position int, action Action, now time.Time) error {
	if err := s.Store.Act(ctx, evening, position, action, now); err != nil {
		return err
	}
	if action == Done && s.Bookmarks != nil {
		s.archiveDone(ctx, now)
	}
	return nil
}

// archiveDone archives in Karakeep what is Done and not archived yet, and
// returns the Bookmarks for which that still did not work.
func (s *Service) archiveDone(ctx context.Context, now time.Time) []string {
	ids, err := s.Store.ToArchive(ctx)
	if err != nil {
		slog.WarnContext(ctx, "evening set: reading what to archive failed", "component", "eveningset", "err", err)
		return nil
	}
	if len(ids) == 0 {
		return nil
	}
	pasts, err := s.Store.Pasts(ctx)
	if err != nil {
		slog.WarnContext(ctx, "evening set: reading what to archive failed", "component", "eveningset", "err", err)
		return ids
	}
	for i, id := range ids {
		if err := s.archive(ctx, id, pasts[id]); err != nil {
			slog.WarnContext(ctx, "evening set: archiving failed, will try again", "component", "eveningset", "waiting", len(ids)-i)
			return ids[i:] // the rest would wait for the same timeout
		}
		if err := s.Store.Archived(ctx, id, now); err != nil {
			slog.WarnContext(ctx, "evening set: recording an archived Bookmark failed", "component", "eveningset", "err", err)
		}
	}
	return nil
}

// archive archives a Bookmark, unless it was saved again since it was offered:
// then it stays in the Pile, to come back. One that is gone needs nothing.
func (s *Service) archive(ctx context.Context, id string, past Past) error {
	b, err := s.Bookmarks.Bookmark(ctx, id)
	if err == nil {
		for _, m := range markers(b.Note) {
			if _, seen := past.Seen[m]; !seen {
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

var (
	// markerLine is a line n8n writes into a note to know its own work
	// (n8n/src/savedlinks.js). A link saved twice has several.
	markerLine = regexp.MustCompile(`(?m)^[ \t]*todoist(?:-subtasks)?:\S*[ \t\r]*$`)
	blankLines = regexp.MustCompile(`\n\s*\n`)
)

// why is what the reader wrote when saving: the note without n8n's markers.
func why(note string) string {
	return strings.TrimSpace(blankLines.ReplaceAllString(markerLine.ReplaceAllString(note, ""), "\n\n"))
}
