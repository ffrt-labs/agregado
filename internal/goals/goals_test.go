package goals

import (
	"errors"
	"strings"
	"testing"
)

func list() List {
	return List{
		{ID: 1, Text: Text{Title: "Learn sailing", Why: "A trip in spring"}, Active: true},
		{ID: 2, Text: Text{Title: "Build a shed", Why: "The bikes rust"}, Active: true},
		{ID: 3, Text: Text{Title: "Read music", Why: "To play with friends"}},
	}
}

func TestOnlyActiveGoalsAreActive(t *testing.T) {
	got := list().Active()
	if len(got) != 2 || got[0].ID != 1 || got[1].ID != 2 {
		t.Fatalf("active = %+v", got)
	}
}

// Stored matches are kept under the version, so it changes with anything
// that can change a match, and with nothing else.
func TestTheVersionChangesOnlyWithTheActiveGoals(t *testing.T) {
	before := list().Version()
	for name, c := range map[string]struct {
		change  func(List) List
		changes bool
	}{
		"nothing":                   {func(l List) List { return l }, false},
		"another order":             {func(l List) List { l[0], l[1] = l[1], l[0]; return l }, false},
		"a Parked Goal reworded":    {func(l List) List { l[2].Title = "Sing"; return l }, false},
		"a Parked Goal removed":     {func(l List) List { return l[:2] }, false},
		"an active title reworded":  {func(l List) List { l[0].Title = "Learn to sail"; return l }, true},
		"an active reason reworded": {func(l List) List { l[0].Why = "A trip in autumn"; return l }, true},
		"words moved between lines": {func(l List) List { l[0].Title, l[0].Why = "Learn", "sailing A trip in spring"; return l }, true},
		"one Parked":                {func(l List) List { l[0].Active = false; return l }, true},
		"one made active":           {func(l List) List { l[2].Active = true; return l }, true},
		"an active one removed":     {func(l List) List { return l[1:] }, true},
		"replaced by the same text": {func(l List) List { l[0].ID = 9; return l }, true},
	} {
		if after := c.change(list()).Version(); (after != before) != c.changes {
			t.Errorf("%s: version changed = %v, want %v", name, after != before, c.changes)
		}
	}
	if (List{}).Version() == "" {
		t.Error("no Goals have no version")
	}
}

func TestAGoalNeedsATitleAndOneLineOnWhy(t *testing.T) {
	got, err := NewText("  Learn   sailing ", "A trip\r\n in spring\n")
	if err != nil || got != (Text{Title: "Learn sailing", Why: "A trip in spring"}) {
		t.Fatalf("text = %+v, %v", got, err)
	}
	for _, c := range [][2]string{
		{"", "why"}, {" ", "why"}, {"title", " \n"},
		{strings.Repeat("ü", 121), "why"}, {"title", strings.Repeat("ü", 281)},
	} {
		var invalid *InvalidError
		if _, err := NewText(c[0], c[1]); !errors.As(err, &invalid) {
			t.Errorf("NewText(%.10q, %.10q) = %v, want InvalidError", c[0], c[1], err)
		}
	}
	if _, err := NewText(strings.Repeat("ü", 120), strings.Repeat("ü", 280)); err != nil {
		t.Errorf("the longest Goal is refused: %v", err)
	}
}
