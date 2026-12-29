package eveningset

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/karakeep"
)

const (
	// ExpireDays is how long a Bookmark that matches no Goal waits to be
	// decided on, counted from when it was last saved.
	ExpireDays = 30
	// ExpireSkips is how many evenings a Bookmark can be Skipped, whatever it
	// matches.
	ExpireSkips = 3
)

// Past is what is stored about one Bookmark.
type Past struct {
	// Seen is when a build first saw it, under "", and each of its markers.
	Seen map[string]time.Time
	// Skipped are the evenings it was Skipped.
	Skipped []time.Time
	// ExpiredAt is when it last Expired, nil if it never did. A later save
	// undoes that.
	ExpiredAt *time.Time
	// BroughtBackBy are the Goals that brought it back in a set that was
	// opened.
	BroughtBackBy []int64
}

// candidate is a Bookmark that could be offered tonight.
type candidate struct {
	// Bookmark is as Karakeep lists it: untrusted, and without its copy.
	Bookmark karakeep.Bookmark
	// Goal is the active Goal it matches, nil for none.
	Goal *goals.Goal
	// GoalUnknown: the model has not been asked yet, or could not say.
	GoalUnknown bool
	// BroughtBack: it had Expired, and Goal can bring it back.
	BroughtBack bool
}

// markerLine is a line n8n writes into a note to know its own work
// (n8n/src/savedlinks.js). Each save adds a todoist:<id>, so one not seen
// before means the link was saved again.
var (
	markerLine = regexp.MustCompile(`(?m)^[ \t]*todoist(-subtasks)?:(\S*)[ \t\r]*$`)
	blankLines = regexp.MustCompile(`\n\s*\n`)
)

// markers are the ids of a note's saves.
func markers(note string) []string {
	var ids []string
	for _, m := range markerLine.FindAllStringSubmatch(note, -1) {
		if m[1] == "" && m[2] != "" {
			ids = append(ids, m[2])
		}
	}
	return ids
}

// why is what the reader wrote when saving: the note without n8n's lines.
func why(note string) string {
	return strings.TrimSpace(blankLines.ReplaceAllString(markerLine.ReplaceAllString(note, ""), "\n\n"))
}

// savedAgain is when b was last seen to have been saved again, zero if it was
// not. Karakeep does not say when, so it is when a build first saw the new
// marker.
func (p Past) savedAgain(b karakeep.Bookmark, launch time.Time) time.Time {
	first, again := p.Seen[""], time.Time{}
	for _, id := range markers(b.Note) {
		if at := p.Seen[id]; at.After(first) && at.After(again) {
			again = at
		}
	}
	// First seen after the launch and yet older: it was in the archive, and a
	// save brought it out. Two markers are two saves.
	if n := len(markers(b.Note)); again.IsZero() && first.After(launch) && (n > 1 || n > 0 && b.CreatedAt.Before(launch)) {
		again = first
	}
	return again
}

// expired says whether c is Expired at now, and since when. Once Expired it
// stays so until it is saved again: a Goal that matches it later can only
// bring it back.
func (p Past) expired(c candidate, launch, now time.Time) (time.Time, bool) {
	again := p.savedAgain(c.Bookmark, launch)
	if p.ExpiredAt != nil && !p.ExpiredAt.Before(again) {
		return *p.ExpiredAt, true
	}
	skips := 0
	for _, evening := range p.Skipped {
		if again.IsZero() || !evening.Before(Evening(again)) {
			skips++
		}
	}
	saved := c.Bookmark.CreatedAt
	switch {
	case !again.IsZero():
		saved = again
	case p.startsExpired(c.Bookmark, launch):
		return now, true
	case saved.Before(launch):
		saved = launch
	}
	late := !now.Before(saved.AddDate(0, 0, ExpireDays))
	return now, skips >= ExpireSkips || late && c.Goal == nil && !c.GoalUnknown
}

// see is p with what a look at b now adds: b itself, and markers not seen yet.
func (p Past) see(b karakeep.Bookmark, now time.Time) Past {
	seen := map[string]time.Time{}
	for _, id := range append([]string{""}, markers(b.Note)...) {
		seen[id] = now
	}
	maps.Copy(seen, p.Seen)
	p.Seen = seen
	return p
}

// startsExpired says whether b was in the Pile at the launch and is not one of
// those that start as new: n8n's of the ExpireDays before it.
func (p Past) startsExpired(b karakeep.Bookmark, launch time.Time) bool {
	return p.savedAgain(b, launch).IsZero() && b.CreatedAt.Before(launch) &&
		(len(markers(b.Note)) == 0 || b.CreatedAt.Before(launch.AddDate(0, 0, -ExpireDays)))
}

// canComeBack says whether one of the Goals can bring b back, which Expired at
// since: a Goal that is new since then or, for what started Expired, any. Each
// Goal does it once.
func (p Past) canComeBack(b karakeep.Bookmark, by goals.List, launch, since time.Time) bool {
	started := p.startsExpired(b, launch)
	return slices.ContainsFunc(by, func(g goals.Goal) bool {
		return (started || g.ActivatedAt != nil && g.ActivatedAt.After(since)) && !slices.Contains(p.BroughtBackBy, g.ID)
	})
}

// eligible are the candidates that can be offered, in the order given, the
// Expired ones that a Goal brings back included (pick takes one of them).
// expired are those that Expired just now. One that would Expire unless it
// matches a Goal, which is not known yet, is in neither.
func eligible(all []candidate, pasts map[string]Past, launch, now time.Time) (offer []candidate, expired []string) {
	for _, c := range all {
		past := pasts[c.Bookmark.ID]
		since, isExpired := past.expired(c, launch, now)
		if !isExpired {
			if c.GoalUnknown {
				if _, would := past.expired(candidate{Bookmark: c.Bookmark}, launch, now); would {
					continue
				}
			}
			offer = append(offer, c)
			continue
		}
		if past.ExpiredAt == nil || !past.ExpiredAt.Equal(since) {
			expired = append(expired, c.Bookmark.ID)
		}
		if c.Goal != nil && past.canComeBack(c.Bookmark, goals.List{*c.Goal}, launch, since) {
			c.BroughtBack = true
			offer = append(offer, c)
		}
	}
	return offer, expired
}
