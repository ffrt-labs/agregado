// Package eveningsettest has an in-memory eveningset.Store for tests, and the
// contract it shares with the SQL one, so that what passes against the first
// holds for the second.
package eveningsettest

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

func day(d int) time.Time     { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
func hour(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) }

// StoreContract is what every eveningset.Store must do. open gives a new,
// empty one.
func StoreContract(t *testing.T, open func(*testing.T) eveningset.Store) {
	ctx := context.Background()
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stored := func(t *testing.T, s eveningset.Store, evening time.Time) eveningset.Set {
		t.Helper()
		set, found, err := s.Set(ctx, evening)
		if err != nil || !found {
			t.Fatalf("Set(%s) found %v, %v", evening.Format(time.DateOnly), found, err)
		}
		return set
	}
	bookmarks := func(refs ...string) []eveningset.Item {
		var items []eveningset.Item
		for i, ref := range refs {
			items = append(items, eveningset.Item{Position: i + 1, Kind: eveningset.Bookmark, Ref: ref, Title: "Title of " + ref})
		}
		return items
	}
	save := func(t *testing.T, s eveningset.Store, d int, refs ...string) {
		t.Helper()
		must(t, s.Save(ctx, eveningset.Set{Evening: day(d), BuiltAt: hour(d, 18), Items: bookmarks(refs...)}))
	}

	t.Run("a set reads back as it was saved, and the first one stays", func(t *testing.T) {
		s := open(t)
		if _, found, err := s.Set(ctx, day(1)); found || err != nil {
			t.Fatalf("before any: found %v, %v", found, err)
		}
		set := eveningset.Set{Evening: day(1), BuiltAt: hour(1, 18), Items: []eveningset.Item{
			{Position: 1, Kind: eveningset.Bookmark, Ref: "b", Title: "T", URL: "https://example.com/", Why: "a\nb", GoalID: 7, Goal: "Learn", Minutes: 4},
			{Position: 2, Kind: eveningset.Discovery, Ref: "b", Title: "U"},
		}}
		must(t, s.Save(ctx, set))
		save(t, s, 1, "other")
		got := stored(t, s, day(1))
		if !got.BuiltAt.Equal(set.BuiltAt) || !got.Evening.Equal(set.Evening) || got.OpenedAt != nil {
			t.Errorf("set = %+v", got)
		}
		if !reflect.DeepEqual(got.Items, set.Items) {
			t.Errorf("items = %+v\nwant    %+v", got.Items, set.Items)
		}
	})

	t.Run("only the first launch and the first opening count", func(t *testing.T) {
		s := open(t)
		for _, h := range []int{9, 10} {
			if at, err := s.Launch(ctx, hour(1, h)); err != nil || !at.Equal(hour(1, 9)) {
				t.Errorf("launch at %d = %v, %v", h, at, err)
			}
		}
		save(t, s, 1, "a")
		must(t, s.Opened(ctx, day(1), hour(1, 20)))
		must(t, s.Opened(ctx, day(1), hour(1, 21)))
		if got := stored(t, s, day(1)).OpenedAt; got == nil || !got.Equal(hour(1, 20)) {
			t.Errorf("opened at %v", got)
		}
	})

	t.Run("actions can be repeated, and Done wins over Skip", func(t *testing.T) {
		for _, order := range [][]eveningset.Action{{"done", "skip", "done"}, {"skip", "done", "skip"}} {
			s := open(t)
			save(t, s, 1, "a", "b")
			for i, action := range order {
				must(t, s.Act(ctx, day(1), 1, action, hour(1, 19+i)))
			}
			must(t, s.Act(ctx, day(1), 2, eveningset.Skip, hour(1, 20)))
			must(t, s.Act(ctx, day(1), 2, eveningset.Skip, hour(1, 21)))
			must(t, s.Act(ctx, day(1), 2, eveningset.OpenOriginal, hour(1, 22)))
			must(t, s.Act(ctx, day(1), 2, eveningset.OpenOriginal, hour(1, 23)))
			items := stored(t, s, day(1)).Items
			if items[0].DoneAt == nil || items[0].SkippedAt != nil {
				t.Errorf("%v: %+v", order, items[0])
			}
			if b := items[1]; b.DoneAt != nil || b.SkippedAt == nil || !b.SkippedAt.Equal(hour(1, 20)) || b.OriginalOpenedAt == nil || !b.OriginalOpenedAt.Equal(hour(1, 22)) {
				t.Errorf("skipped twice, opened twice: %+v", b)
			}
			if skips, err := s.Skips(ctx); err != nil || !maps.Equal(skips, map[string]int{"b": 1}) {
				t.Errorf("Skips = %v, %v", skips, err)
			}
		}
	})

	t.Run("an item that is not there is ErrNoItem", func(t *testing.T) {
		s := open(t)
		save(t, s, 1, "a")
		for _, c := range []struct{ d, position int }{{1, 2}, {1, 0}, {2, 1}} {
			for _, action := range []eveningset.Action{eveningset.Done, eveningset.Skip, eveningset.OpenOriginal} {
				if err := s.Act(ctx, day(c.d), c.position, action, hour(1, 20)); !errors.Is(err, eveningset.ErrNoItem) {
					t.Errorf("%s on %+v = %v", action, c, err)
				}
			}
		}
	})

	t.Run("Skips count evenings, of Bookmarks only", func(t *testing.T) {
		s := open(t)
		save(t, s, 1, "a", "b")
		save(t, s, 2, "a")
		must(t, s.Save(ctx, eveningset.Set{Evening: day(3), BuiltAt: hour(3, 18), Items: []eveningset.Item{{Position: 1, Kind: eveningset.Discovery, Ref: "a", Title: "x"}}}))
		for d := 1; d <= 3; d++ {
			must(t, s.Act(ctx, day(d), 1, eveningset.Skip, hour(d, 20)))
		}
		if skips, err := s.Skips(ctx); err != nil || !maps.Equal(skips, map[string]int{"a": 2}) {
			t.Errorf("Skips = %v, %v", skips, err)
		}
	})

	t.Run("a late Done finishes the Bookmark in later sets, and is archived once", func(t *testing.T) {
		s := open(t)
		save(t, s, 1, "a")
		save(t, s, 2, "b", "a")
		save(t, s, 3, "a")
		must(t, s.Act(ctx, day(2), 2, eveningset.Done, hour(3, 20)))
		if stored(t, s, day(1)).Items[0].Acted() {
			t.Error("an earlier set changed")
		}
		if items := stored(t, s, day(2)).Items; items[0].Acted() || items[1].DoneAt == nil {
			t.Errorf("its set = %+v", items)
		}
		if stored(t, s, day(3)).Items[0].DoneAt == nil {
			t.Error("the later set still offers it")
		}
		if ids, err := s.ToArchive(ctx); err != nil || !slices.Equal(ids, []string{"a"}) {
			t.Errorf("ToArchive = %v, %v", ids, err)
		}
		must(t, s.Archived(ctx, "a", hour(3, 21)))
		if ids, err := s.ToArchive(ctx); err != nil || len(ids) != 0 {
			t.Errorf("ToArchive after = %v, %v", ids, err)
		}
		// Saved again since: Done in an old set, repeated, archives nothing.
		must(t, s.Act(ctx, day(2), 2, eveningset.Done, hour(4, 9)))
		if ids, _ := s.ToArchive(ctx); len(ids) != 0 {
			t.Errorf("a repeated Done asks to archive %v again", ids)
		}
	})

	t.Run("a Discovery that is Done is not archived", func(t *testing.T) {
		s := open(t)
		must(t, s.Save(ctx, eveningset.Set{Evening: day(1), BuiltAt: hour(1, 18), Items: []eveningset.Item{{Position: 1, Kind: eveningset.Discovery, Ref: "x", Title: "x"}}}))
		must(t, s.Act(ctx, day(1), 1, eveningset.Done, hour(1, 20)))
		if ids, err := s.ToArchive(ctx); err != nil || len(ids) != 0 {
			t.Errorf("ToArchive = %v, %v", ids, err)
		}
	})

	t.Run("matches are kept per version of the Goals", func(t *testing.T) {
		s := open(t)
		must(t, s.SaveMatch(ctx, "v1", "a", 3))
		must(t, s.SaveMatch(ctx, "v1", "b", 0))
		must(t, s.SaveMatch(ctx, "v2", "a", 0))
		must(t, s.SaveMatch(ctx, "v2", "a", 0))
		for version, want := range map[string]map[string]int64{"v1": {"a": 3, "b": 0}, "v2": {"a": 0}, "v3": {}} {
			if got, err := s.Matches(ctx, version); err != nil || !maps.Equal(got, want) {
				t.Errorf("Matches(%s) = %v, %v", version, got, err)
			}
		}
	})

	t.Run("a day has only so many matching calls, however many ask at once", func(t *testing.T) {
		s := open(t)
		var taken atomic.Int32
		var wg sync.WaitGroup
		for range 12 {
			wg.Go(func() {
				ok, err := s.TakeMatchCall(ctx, day(1), 5)
				if err != nil {
					t.Error(err)
				}
				if ok {
					taken.Add(1)
				}
			})
		}
		wg.Wait()
		if taken.Load() != 5 {
			t.Errorf("%d calls taken, want 5", taken.Load())
		}
		if ok, err := s.TakeMatchCall(ctx, day(2), 5); err != nil || !ok {
			t.Errorf("the next day = %v, %v", ok, err)
		}
		if ok, err := s.TakeMatchCall(ctx, day(3), 0); err != nil || ok {
			t.Errorf("a limit of none = %v, %v", ok, err)
		}
	})
}
