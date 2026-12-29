package eveningset

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxTakeaway is the longest a Takeaway can be, in characters.
const MaxTakeaway = 500

// ErrTakeaway: the text is blank or longer than MaxTakeaway.
var ErrTakeaway = errors.New("a Takeaway is one line of at most 500 characters")

// AsksTakeaway says whether finishing the item asks what the reader will use
// from it: it is a Bookmark and it matched a Goal.
func (i Item) AsksTakeaway() bool { return i.Kind == Bookmark && i.GoalID != 0 }

// Item is one item of an evening's set, or ErrNoItem.
func (s *Service) Item(ctx context.Context, evening time.Time, position int) (Item, error) {
	set, _, err := s.Store.Set(ctx, evening)
	if err != nil {
		return Item{}, err
	}
	for _, i := range set.Items {
		if i.Position == position {
			return i, nil
		}
	}
	return Item{}, ErrNoItem
}

// Takeaway keeps what the reader will use from an item, on one line. It is
// ErrTakeaway when that is no Takeaway, and ErrNoItem on an item that does not
// ask for one. Sent again it replaces what is there, so a repeat changes
// nothing.
func (s *Service) Takeaway(ctx context.Context, evening time.Time, position int, text string, now time.Time) error {
	line := strings.Join(strings.FieldsFunc(strings.ToValidUTF8(text, ""), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if line == "" || utf8.RuneCountInString(line) > MaxTakeaway {
		return ErrTakeaway
	}
	return s.Store.Takeaway(ctx, evening, position, line, now)
}
