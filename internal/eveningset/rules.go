package eveningset

import (
	"regexp"
	"slices"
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
	// BroughtBack: it had Expired, and Goal is new.
	BroughtBack bool
}

// marker is the line n8n adds to a note with each save (n8n/src/savedlinks.js),
// so a marker not seen before means the link was saved again.
var marker = regexp.MustCompile(`(?m)^[ \t]*todoist:([\w-]+)[ \t\r]*$`)

func markers(note string) []string {
	var ids []string
	for _, m := range marker.FindAllStringSubmatch(note, -1) {
		ids = append(ids, m[1])
	}
	return ids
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
	case saved.Before(launch):
		// Saved by n8n shortly before launch: it starts as new.
		if len(markers(c.Bookmark.Note)) == 0 || saved.Before(launch.AddDate(0, 0, -ExpireDays)) {
			return now, true
		}
		saved = launch
	}
	late := !now.Before(saved.AddDate(0, 0, ExpireDays))
	return now, skips >= ExpireSkips || late && c.Goal == nil && !c.GoalUnknown
}

// eligible are the candidates that can be offered, in the order given, with at
// most one Expired one that a new Goal brings back. expired are those that
// Expired just now. One that would Expire unless it matches a Goal, which is
// not known yet, is in neither.
func eligible(all []candidate, pasts map[string]Past, launch, now time.Time) (offer []candidate, expired []string) {
	broughtBack := false
	for _, c := range all {
		past := pasts[c.Bookmark.ID]
		since, isExpired := past.expired(c, launch, now)
		switch {
		case !isExpired:
			if c.GoalUnknown {
				if _, would := past.expired(candidate{Bookmark: c.Bookmark}, launch, now); would {
					continue
				}
			}
			offer = append(offer, c)
		case past.ExpiredAt == nil || !past.ExpiredAt.Equal(since):
			expired = append(expired, c.Bookmark.ID)
		case !broughtBack && c.Goal != nil && c.Goal.ActivatedAt != nil && c.Goal.ActivatedAt.After(since) && !slices.Contains(past.BroughtBackBy, c.Goal.ID):
			broughtBack, c.BroughtBack = true, true
			offer = append(offer, c)
		}
	}
	return offer, expired
}
