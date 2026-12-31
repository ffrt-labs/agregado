package eveningset

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	// MaxItems is the most a set offers, MaxDiscoveries how many of them can
	// be Discoveries (000037 holds the first limit too).
	MaxItems       = 5
	MaxDiscoveries = 2
)

var (
	// ErrUnavailable: Karakeep did not answer. Its text is safe to log and to
	// show, unlike internal/karakeep's errors, which can name the host.
	ErrUnavailable = errors.New("the saved links cannot be reached")
	// ErrNoItem: no set has that item.
	ErrNoItem = errors.New("no such item in an Evening Set")
)

// Kind is what an item is.
type Kind string

const (
	Bookmark  Kind = "bookmark"
	Discovery Kind = "discovery"
)

// ItemID names an item for good, as a set never changes: an action made
// offline and sent the next day still counts for its own evening.
type ItemID struct {
	Evening time.Time
	// Position is the item's place in that evening's set, from 1.
	Position int
}

// Item is one thing to read, as it was when the set was built.
type Item struct {
	// Position is its place in the set (ItemID).
	Position int
	Kind     Kind
	// Ref is the Bookmark's ID in Karakeep, or the Discovery's Article ID.
	Ref   string
	Title string
	// URL is the original, http or https, or "" when there is none.
	URL string
	// Why is why it was saved: the Bookmark's note without n8n's markers.
	Why string
	// GoalID and Goal are the active Goal it matches, 0 and "" for none. Goal
	// is the Goal's text then, kept when it is reworded or removed.
	GoalID int64
	Goal   string
	// Minutes is the reading time of its readable copy, 0 when it has none.
	Minutes int
	// BroughtBack: it had Expired, and its Goal, a new one, brought it back.
	BroughtBack bool
	// Source names the Source a Discovery came from, "" for a Bookmark.
	Source string

	SkippedAt, DoneAt *time.Time
	// OriginalOpenedAt is when its original was first opened from the set.
	OriginalOpenedAt *time.Time
	// Takeaway is what the reader will use from it, "" for none.
	Takeaway string
}

// Acted says the item is finished with, for tonight at least.
func (i Item) Acted() bool { return i.SkippedAt != nil || i.DoneAt != nil }

// Host names where the item is from, "" when it has no URL.
func (i Item) Host() string {
	u, err := url.Parse(i.URL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// Set is one evening's items, built once and never changed; only what was
// done with them is.
type Set struct {
	Evening time.Time
	BuiltAt time.Time
	// OpenedAt is when the page first showed it, nil if it never did.
	OpenedAt *time.Time
	Items    []Item
}

// Used says whether the reader did anything with the set. An item acted on
// offline can arrive before the page was ever shown online.
func (s Set) Used() bool {
	return s.OpenedAt != nil || slices.ContainsFunc(s.Items, func(i Item) bool { return i.Acted() || i.OriginalOpenedAt != nil })
}

// Waiting are the items neither Done nor Skipped, in order.
func (s Set) Waiting() []Item {
	var waiting []Item
	for _, i := range s.Items {
		if !i.Acted() {
			waiting = append(waiting, i)
		}
	}
	return waiting
}

// MinutesWaiting is how long those take to read. An item without a copy, a
// Discovery included, has no known length and counts as none.
func (s Set) MinutesWaiting() int {
	minutes := 0
	for _, i := range s.Waiting() {
		minutes += i.Minutes
	}
	return minutes
}

// Action is what the reader does with an item. Each is safe to repeat.
type Action string

const (
	// Done archives the Bookmark. It wins over a Skip, whichever came first.
	Done Action = "done"
	// Skip counts once per item, so once per Bookmark per evening. It says
	// nothing on an item that is Done.
	Skip Action = "skip"
	// OpenOriginal records that the original was opened. The item still
	// waits.
	OpenOriginal Action = "open"
)

// ParseAction reads an Action from a path.
func ParseAction(s string) (Action, bool) {
	a := Action(s)
	return a, a == Done || a == Skip || a == OpenOriginal
}

// Store keeps the sets and what was done with them (storage.EveningSetRepo).
// eveningsettest.StoreContract says how it behaves.
type Store interface {
	// Launch is when the first set was tried with Karakeep answering: at, the
	// first time it is called, and that same moment ever after.
	Launch(ctx context.Context, at time.Time) (time.Time, error)
	// Set is an evening's set, if one is stored.
	Set(ctx context.Context, evening time.Time) (Set, bool, error)
	// Save stores a set, unless its evening has one already.
	Save(ctx context.Context, set Set) error
	// Opened records the first time the set was shown.
	Opened(ctx context.Context, evening, at time.Time) error
	// Act records an action, or is ErrNoItem. Done also finishes the same
	// thing in a later set, where it was offered before a Done made offline
	// arrived; not from the set on that first had it as saved again (Saw).
	Act(ctx context.Context, id ItemID, action Action, at time.Time) error
	// Takeaway keeps the reader's line on a Bookmark that matched a Goal, in
	// place of one already there, or is ErrNoItem.
	Takeaway(ctx context.Context, id ItemID, text string, at time.Time) error
	// Record is what the trial counts.
	Record(ctx context.Context) (Record, error)
	// ToArchive are the Bookmarks Done but not archived in Karakeep yet, and
	// when the latest set each is Done in was built: what was saved again
	// after that is not Done.
	ToArchive(ctx context.Context) (map[string]time.Time, error)
	Archived(ctx context.Context, bookmarkID string, at time.Time) error
	// Saw records the Bookmarks a build saw at that moment, each with its
	// markers. Only the first time each was seen is kept.
	Saw(ctx context.Context, markers map[string][]string, at time.Time) error
	// Expire records that Bookmarks Expired at that moment.
	Expire(ctx context.Context, bookmarkIDs []string, at time.Time) error
	// Pasts is what is stored of each Bookmark, by its ID.
	Pasts(ctx context.Context) (map[string]Past, error)
	// DiscoveryTrial tells how the two kinds of Discovery did.
	DiscoveryTrial(ctx context.Context) (DiscoveryTrial, error)

	// Matches is what is known, for one version of the Goals, of the Goal
	// each Bookmark matches. A Bookmark never asked about is absent.
	Matches(ctx context.Context, goalsVersion string) (map[string]Match, error)
	// MatchCalls is how many matching calls the UTC day of at has had.
	MatchCalls(ctx context.Context, at time.Time) (int, error)
	// ClaimMatch takes one of the day's calls, up to limit, to ask about a
	// Bookmark at that moment. Nobody else can ask about it before until,
	// however many try at once, unless RetryMatch says so.
	ClaimMatch(ctx context.Context, goalsVersion, bookmarkID string, at, until time.Time, limit int) (Claim, error)
	// SaveMatch keeps the answer: a Goal's ID, or 0 for none.
	SaveMatch(ctx context.Context, goalsVersion, bookmarkID string, goalID int64, at time.Time) error
	// RetryMatch keeps that there is no answer after so many failures of the
	// Bookmark's own, and when it can be asked about again. An answer stays.
	RetryMatch(ctx context.Context, goalsVersion, bookmarkID string, failures int, at, retryAt time.Time) error
}

// Match is what is known of the Goal a Bookmark matches.
type Match struct {
	// GoalID is the answer, 0 for no Goal. It says nothing before RetryAt is
	// zero.
	GoalID int64
	// At is when it was answered, or else last asked about.
	At time.Time
	// RetryAt is when it can be asked about again, zero once answered.
	RetryAt time.Time
	// Failures is how often asking about it failed for a reason of its own.
	Failures int
}

// Answered says whether GoalID is the model's answer.
func (m Match) Answered() bool { return m.RetryAt.IsZero() }

// Claim is what came of asking to ask.
type Claim int

const (
	// Claimed: ask, a call is taken for it.
	Claimed Claim = iota
	// Taken: it is answered, being asked about, or waits to be retried.
	Taken
	// NoneLeft: the day has had limit calls.
	NoneLeft
)

// MatchDay is the day the calls at that moment count for. Workers AI counts
// its free allowance by UTC days.
func MatchDay(at time.Time) time.Time { return at.UTC().Truncate(24 * time.Hour) }

// DiscoveryTrial is which kind of Discovery gets opened: those that fit a
// Goal, or the surprises.
type DiscoveryTrial struct{ Fitting, Surprise Tally }

// Tally counts the Discoveries in the sets the page showed, and those of them
// whose original was opened.
type Tally struct{ Shown, Opened int }
