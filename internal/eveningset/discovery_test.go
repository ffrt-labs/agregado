package eveningset_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/goals"
)

// passedOver is an Article Index: what fits a Goal, by the text the Goal was
// embedded as, and one surprise.
type passedOver struct {
	fits     map[string]eveningset.PassedOver
	surprise eveningset.PassedOver
	err      error
	excluded [][]string
}

func (p *passedOver) Embed(_ context.Context, text string) (eveningset.Vector, error) {
	return eveningset.Vector{Model: text}, nil
}

func (p *passedOver) Fitting(_ context.Context, goal eveningset.Vector, exclude []string) (eveningset.PassedOver, bool, error) {
	a, found := p.fits[goal.Model]
	return a, found, p.err
}

func (p *passedOver) Surprise(_ context.Context, exclude []string) (eveningset.PassedOver, bool, error) {
	p.excluded = append(p.excluded, exclude)
	return p.surprise, p.surprise.ID != "", nil
}

func article(id string, distance float64) eveningset.PassedOver {
	return eveningset.PassedOver{ID: id, Title: "Title " + id, URL: "https://example.org/" + id, Source: "Source " + id, Distance: distance}
}

func wanted(free int) eveningset.Wanted {
	return eveningset.Wanted{Free: free, Saved: []string{"https://example.com/saved"}, Goals: goals.List{
		{ID: 1, Text: goals.Text{Title: "Learn sailing", Why: "A trip"}, Active: true},
		{ID: 2, Text: goals.Text{Title: "Play chess", Why: "Fun"}, Active: true},
		{ID: 3, Text: goals.Text{Title: "Parked", Why: "Later"}},
	}}
}

func TestDiscoveriesAreOneThatFitsAGoalThenOneSurprise(t *testing.T) {
	both := func() *passedOver {
		return &passedOver{surprise: article("s", 0), fits: map[string]eveningset.PassedOver{
			"Learn sailing\nA trip": article("far", 0.4), "Play chess\nFun": article("near", 0.2), "Parked\nLater": article("parked", 0)}}
	}
	for name, c := range map[string]struct {
		index  func() *passedOver
		free   int
		embeds bool
		want   []string
	}{
		"both, the nearest Goal's":            {both, 2, true, []string{"near", "s"}},
		"one place":                           {both, 1, true, []string{"near"}},
		"nothing fits a Goal":                 {func() *passedOver { p := both(); p.fits = nil; return p }, 2, true, []string{"s"}},
		"no surprise":                         {func() *passedOver { p := both(); p.surprise = eveningset.PassedOver{}; return p }, 2, true, []string{"near"}},
		"the Goals cannot be read as vectors": {both, 2, false, []string{"s"}},
		"the search for a Goal's fails":       {func() *passedOver { p := both(); p.err = errors.New("no"); return p }, 2, true, []string{"s"}},
		"neither":                             {func() *passedOver { return &passedOver{} }, 2, true, nil},
	} {
		index := c.index()
		finder := eveningset.Finder{Articles: index}
		if c.embeds {
			finder.Embedder = index
		}
		got, err := finder.Discover(ctx, wanted(c.free))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(refs(got), append([]string{}, c.want...)) {
			t.Errorf("%s: %v, want %v", name, refs(got), c.want)
		}
	}
}

func TestADiscoverySaysWhichKindItIsAndItsSource(t *testing.T) {
	index := &passedOver{surprise: article("s", 0), fits: map[string]eveningset.PassedOver{"Play chess\nFun": article("g", 0.2)}}
	r := newRig(t, func(c *eveningset.Config) { c.Discoveries = eveningset.Finder{Articles: index, Embedder: index} })
	r.goals.List = wanted(2).Goals
	r.save("saved", 1)
	items := r.tonight(berlin(2, 20)).Set.Items
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	if fits := items[1]; fits.Kind != eveningset.Discovery || fits.GoalID != 2 || fits.Goal != "Play chess" || fits.Source != "Source g" || fits.Title != "Title g" || fits.URL != "https://example.org/g" {
		t.Errorf("the one for a Goal = %+v", fits)
	}
	if surprise := items[2]; surprise.Kind != eveningset.Discovery || surprise.GoalID != 0 || surprise.Goal != "" || surprise.Source != "Source s" {
		t.Errorf("the surprise = %+v", surprise)
	}
	// Neither what is saved nor the other Discovery's page, from another Source.
	if got := index.excluded; len(got) != 1 || !slices.Equal(got[0], []string{"https://example.com/saved", "https://example.org/g"}) {
		t.Errorf("the surprise was told of %v", got)
	}
}
