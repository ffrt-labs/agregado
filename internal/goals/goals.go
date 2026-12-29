// Package goals holds what the reader is learning or building now
// (CONTEXT.md: Goal). The active Goals say which Bookmarks come back first in
// the Evening Set (ADR-0019); Parked ones affect nothing. They are written in
// Settings and are not PREFERENCES.md, which describes taste.
package goals

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxActive is how many Goals can be active at once. The goals table holds
// the same limit (000036), as one slot per active Goal.
const MaxActive = 3

// The longest a Goal's lines can be, in characters: each is one line on a
// phone, and goes into the matching prompt.
const (
	MaxTitle = 120
	MaxWhy   = 280
)

var (
	// ErrNotFound: no Goal has that id, such as one removed in another tab.
	ErrNotFound = errors.New("no such Goal")
	// ErrFull: MaxActive Goals are active, so one must be Parked first.
	ErrFull = errors.New("three Goals are already active")
)

// InvalidError says why a Goal's text was refused, for the reader.
type InvalidError struct{ Reason string }

func (e *InvalidError) Error() string { return e.Reason }

// Text is what the reader writes: the Goal, and one line on why.
type Text struct {
	Title string `json:"title"`
	Why   string `json:"why"`
}

// NewText is a Goal's text with each part on one line, or an InvalidError.
func NewText(title, why string) (Text, error) {
	t := Text{Title: strings.Join(strings.Fields(title), " "), Why: strings.Join(strings.Fields(why), " ")}
	switch {
	case t.Title == "":
		return Text{}, &InvalidError{"write what the Goal is"}
	case t.Why == "":
		return Text{}, &InvalidError{"write one line on why"}
	case utf8.RuneCountInString(t.Title) > MaxTitle:
		return Text{}, &InvalidError{fmt.Sprintf("the Goal is longer than %d characters", MaxTitle)}
	case utf8.RuneCountInString(t.Why) > MaxWhy:
		return Text{}, &InvalidError{fmt.Sprintf("the line on why is longer than %d characters", MaxWhy)}
	}
	return t, nil
}

// Goal is active or Parked.
type Goal struct {
	ID int64 `json:"id"`
	Text
	Active bool `json:"active"`
	// ActivatedAt is when the Goal last became active, kept while Parked; nil
	// if it never was. Rewording does not move it.
	ActivatedAt *time.Time `json:"activated_at"`
}

// List is every Goal, active and Parked, as read at one moment.
type List []Goal

// Active are the Goals that say which Bookmarks come back first.
func (l List) Active() List {
	var active List
	for _, g := range l {
		if g.Active {
			active = append(active, g)
		}
	}
	return active
}

// Version names the active Goals and their text. It changes whenever they
// do, so what was matched under another version is stale. It is read from the
// Goals themselves: the same ones made active again have the same version, and
// matches stored under it still hold.
func (l List) Version() string {
	active := l.Active()
	slices.SortFunc(active, func(a, b Goal) int { return int(a.ID - b.ID) })
	type matched struct {
		ID int64
		Text
	}
	named := make([]matched, 0, len(active))
	for _, g := range active {
		named = append(named, matched{g.ID, g.Text})
	}
	raw, _ := json.Marshal(named) // numbers and strings always encode
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}
