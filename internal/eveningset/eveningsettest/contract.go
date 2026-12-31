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

// Store is all that is stored about the Evening Sets.
type Store interface {
	eveningset.Store
	eveningset.NotificationStore
}

// StoreContract is what every eveningset.Store must do. open gives a new,
// empty one.
func StoreContract(t *testing.T, open func(*testing.T) Store) {
	ctx := context.Background()
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stored := func(t *testing.T, s Store, evening time.Time) eveningset.Set {
		t.Helper()
		set, found, err := s.Set(ctx, evening)
		if err != nil || !found {
			t.Fatalf("Set(%s) found %v, %v", evening.Format(time.DateOnly), found, err)
		}
		return set
	}
	past := func(t *testing.T, s eveningset.Store, id string) eveningset.Past {
		t.Helper()
		pasts, err := s.Pasts(ctx)
		must(t, err)
		return pasts[id]
	}
	bookmarks := func(refs ...string) []eveningset.Item {
		var items []eveningset.Item
		for i, ref := range refs {
			items = append(items, eveningset.Item{Position: i + 1, Kind: eveningset.Bookmark, Ref: ref, Title: "Title of " + ref})
		}
		return items
	}
	save := func(t *testing.T, s Store, d int, refs ...string) {
		t.Helper()
		must(t, s.Save(ctx, eveningset.Set{Evening: day(d), BuiltAt: hour(d, 18), Items: bookmarks(refs...)}))
	}

	t.Run("a set reads back as it was saved, and the first one stays", func(t *testing.T) {
		s := open(t)
		if _, found, err := s.Set(ctx, day(1)); found || err != nil {
			t.Fatalf("before any: found %v, %v", found, err)
		}
		set := eveningset.Set{Evening: day(1), BuiltAt: hour(1, 18), Items: []eveningset.Item{
			{Position: 1, Kind: eveningset.Bookmark, Ref: "b", Title: "T", URL: "https://example.com/", Why: "a\nb", GoalID: 7, Goal: "Learn", Minutes: 4, BroughtBack: true},
			{Position: 2, Kind: eveningset.Discovery, Ref: "b", Title: "U", Source: "Morning Brief"},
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
				must(t, s.Act(ctx, eveningset.ItemID{Evening: day(1), Position: 1}, action, hour(1, 19+i)))
			}
			must(t, s.Act(ctx, eveningset.ItemID{Evening: day(1), Position: 2}, eveningset.Skip, hour(1, 20)))
			must(t, s.Act(ctx, eveningset.ItemID{Evening: day(1), Position: 2}, eveningset.Skip, hour(1, 21)))
			must(t, s.Act(ctx, eveningset.ItemID{Evening: day(1), Position: 2}, eveningset.OpenOriginal, hour(1, 22)))
			must(t, s.Act(ctx, eveningset.ItemID{Evening: day(1), Position: 2}, eveningset.OpenOriginal, hour(1, 23)))
			items := stored(t, s, day(1)).Items
			if items[0].DoneAt == nil || items[0].SkippedAt != nil {
				t.Errorf("%v: %+v", order, items[0])
			}
			if b := items[1]; b.DoneAt != nil || b.SkippedAt == nil || !b.SkippedAt.Equal(hour(1, 20)) || b.OriginalOpenedAt == nil || !b.OriginalOpenedAt.Equal(hour(1, 22)) {
				t.Errorf("skipped twice, opened twice: %+v", b)
			}
			if a, b := past(t, s, "a"), past(t, s, "b"); len(a.Skipped) != 0 || !slices.Equal(b.Skipped, []time.Time{day(1)}) {
				t.Errorf("%v: Skipped = %v and %v", order, a.Skipped, b.Skipped)
			}
		}
	})

	t.Run("an item that is not there is ErrNoItem", func(t *testing.T) {
		s := open(t)
		save(t, s, 1, "a")
		for _, c := range []struct{ d, position int }{{1, 2}, {1, 0}, {2, 1}} {
			for _, action := range []eveningset.Action{eveningset.Done, eveningset.Skip, eveningset.OpenOriginal} {
				if err := s.Act(ctx, eveningset.ItemID{Evening: day(c.d), Position: c.position}, action, hour(1, 20)); !errors.Is(err, eveningset.ErrNoItem) {
					t.Errorf("%s on %+v = %v", action, c, err)
				}
			}
		}
	})

	t.Run("a Bookmark's Skips are evenings, and a Discovery's are not its own", func(t *testing.T) {
		s := open(t)
		save(t, s, 1, "a", "b")
		save(t, s, 2, "a")
		must(t, s.Save(ctx, eveningset.Set{Evening: day(3), BuiltAt: hour(3, 18), Items: []eveningset.Item{{Position: 1, Kind: eveningset.Discovery, Ref: "a", Title: "x"}}}))
		for d := 1; d <= 3; d++ {
			must(t, s.Act(ctx, eveningset.ItemID{Evening: day(d), Position: 1}, eveningset.Skip, hour(d, 20)))
		}
		if got := past(t, s, "a").Skipped; !slices.Equal(got, []time.Time{day(1), day(2)}) {
			t.Errorf("Skipped = %v", got)
		}
	})

	t.Run("a Bookmark and each marker keep when they were first seen", func(t *testing.T) {
		s := open(t)
		must(t, s.Saw(ctx, nil, hour(1, 18)))
		must(t, s.Saw(ctx, map[string][]string{"a": {"1"}, "b": nil}, hour(1, 19)))
		must(t, s.Saw(ctx, map[string][]string{"a": {"1", "2", "2"}, "b": {"1"}}, hour(2, 19)))
		must(t, s.Saw(ctx, map[string][]string{"a": {"2"}}, hour(3, 19)))
		for id, want := range map[string]map[string]time.Time{
			"a": {"": hour(1, 19), "1": hour(1, 19), "2": hour(2, 19)},
			"b": {"": hour(1, 19), "1": hour(2, 19)},
			"c": nil,
		} {
			if got := past(t, s, id).Seen; !maps.EqualFunc(got, want, time.Time.Equal) {
				t.Errorf("%s was seen %v, want %v", id, got, want)
			}
		}
	})

	t.Run("a Bookmark keeps when it last Expired", func(t *testing.T) {
		s := open(t)
		must(t, s.Expire(ctx, nil, hour(1, 19)))
		must(t, s.Expire(ctx, []string{"a", "b"}, hour(1, 19)))
		must(t, s.Expire(ctx, []string{"a"}, hour(2, 19)))
		for id, want := range map[string]time.Time{"a": hour(2, 19), "b": hour(1, 19)} {
			if got := past(t, s, id).ExpiredAt; got == nil || !got.Equal(want) {
				t.Errorf("%s Expired at %v, want %v", id, got, want)
			}
		}
		if got := past(t, s, "c").ExpiredAt; got != nil {
			t.Errorf("c Expired at %v", got)
		}
	})

	t.Run("a Goal brought a Bookmark back once the set was opened", func(t *testing.T) {
		s := open(t)
		for d := 1; d <= 2; d++ {
			items := bookmarks("a", "b")
			items[0].GoalID, items[0].Goal, items[0].BroughtBack = int64(d), "G", true
			items[1].GoalID, items[1].Goal = 9, "H"
			must(t, s.Save(ctx, eveningset.Set{Evening: day(d), BuiltAt: hour(d, 18), Items: items}))
		}
		must(t, s.Opened(ctx, day(2), hour(2, 20)))
		if a, b := past(t, s, "a").BroughtBackBy, past(t, s, "b").BroughtBackBy; !slices.Equal(a, []int64{2}) || len(b) != 0 {
			t.Errorf("brought back by %v and %v", a, b)
		}
	})

	t.Run("a late Done finishes the Bookmark in later sets, and is archived once", func(t *testing.T) {
		s := open(t)
		save(t, s, 1, "a")
		save(t, s, 2, "b", "a")
		save(t, s, 3, "a")
		must(t, s.Act(ctx, eveningset.ItemID{Evening: day(2), Position: 2}, eveningset.Done, hour(3, 20)))
		if stored(t, s, day(1)).Items[0].Acted() {
			t.Error("an earlier set changed")
		}
		if items := stored(t, s, day(2)).Items; items[0].Acted() || items[1].DoneAt == nil {
			t.Errorf("its set = %+v", items)
		}
		if stored(t, s, day(3)).Items[0].DoneAt == nil {
			t.Error("the later set still offers it")
		}
		if ids, err := s.ToArchive(ctx); err != nil || len(ids) != 1 || !ids["a"].Equal(hour(3, 18)) {
			t.Errorf("ToArchive = %v, %v", ids, err)
		}
		must(t, s.Archived(ctx, "a", hour(3, 21)))
		if ids, err := s.ToArchive(ctx); err != nil || len(ids) != 0 {
			t.Errorf("ToArchive after = %v, %v", ids, err)
		}
		// Saved again since: Done in an old set, repeated, archives nothing.
		must(t, s.Act(ctx, eveningset.ItemID{Evening: day(2), Position: 2}, eveningset.Done, hour(4, 9)))
		if ids, _ := s.ToArchive(ctx); len(ids) != 0 {
			t.Errorf("a repeated Done asks to archive %v again", ids)
		}
	})

	t.Run("a late Done does not finish what was saved again since", func(t *testing.T) {
		s := open(t)
		see := func(d int, markers ...string) {
			t.Helper()
			must(t, s.Saw(ctx, map[string][]string{"a": markers}, hour(d, 18)))
			save(t, s, d, "a")
		}
		see(1, "1")
		see(2, "1")
		see(3, "1", "2") // saved again
		see(4, "1", "2")
		must(t, s.Act(ctx, eveningset.ItemID{Evening: day(1), Position: 1}, eveningset.Done, hour(4, 20)))
		for d, want := range map[int]bool{1: true, 2: true, 3: false, 4: false} {
			if got := stored(t, s, day(d)).Items[0].DoneAt != nil; got != want {
				t.Errorf("evening %d: Done = %v, want %v", d, got, want)
			}
		}
		if done, err := s.ToArchive(ctx); err != nil || !done["a"].Equal(hour(2, 18)) {
			t.Errorf("ToArchive = %v, %v; want what the second evening had", done, err)
		}
	})

	t.Run("a Takeaway is kept with its item, and one sent twice is one", func(t *testing.T) {
		s := open(t)
		items := append(bookmarks("a", "b"), eveningset.Item{Position: 3, Kind: eveningset.Discovery, Ref: "x", Title: "x", GoalID: 1, Goal: "G"})
		items[0].GoalID, items[0].Goal, items[0].URL = 1, "G", "https://example.com/a"
		must(t, s.Save(ctx, eveningset.Set{Evening: day(1), BuiltAt: hour(1, 18), Items: items}))
		// Before its Done too: offline they can arrive in either order.
		must(t, s.Takeaway(ctx, eveningset.ItemID{Evening: day(1), Position: 1}, "Use it", hour(1, 20)))
		must(t, s.Act(ctx, eveningset.ItemID{Evening: day(1), Position: 1}, eveningset.Done, hour(1, 20)))
		must(t, s.Takeaway(ctx, eveningset.ItemID{Evening: day(1), Position: 1}, "Use it", hour(3, 20)))
		if got := stored(t, s, day(1)).Items[0]; got.Takeaway != "Use it" || got.DoneAt == nil {
			t.Errorf("item = %+v", got)
		}
		must(t, s.Takeaway(ctx, eveningset.ItemID{Evening: day(1), Position: 1}, "Use it more", hour(3, 21)))
		if got := stored(t, s, day(1)).Items[0].Takeaway; got != "Use it more" {
			t.Errorf("corrected = %q", got)
		}
		// Only a Bookmark that matches a Goal has one.
		for _, position := range []int{0, 2, 3, 4} {
			if err := s.Takeaway(ctx, eveningset.ItemID{Evening: day(1), Position: position}, "x", hour(1, 20)); !errors.Is(err, eveningset.ErrNoItem) {
				t.Errorf("on item %d = %v", position, err)
			}
		}
		later := bookmarks("c", "d")
		later[0].GoalID, later[0].Goal, later[1].GoalID, later[1].Goal = 2, "H", 2, "H"
		must(t, s.Save(ctx, eveningset.Set{Evening: day(2), BuiltAt: hour(2, 18), Items: later}))
		must(t, s.Takeaway(ctx, eveningset.ItemID{Evening: day(2), Position: 2}, "Second", hour(2, 20)))
		must(t, s.Takeaway(ctx, eveningset.ItemID{Evening: day(2), Position: 1}, "First", hour(2, 20)))
		r, err := s.Record(ctx)
		must(t, err)
		want := []eveningset.Written{ // the newest first
			{Evening: day(2), Goal: "H", Title: "Title of d", Text: "Second"},
			{Evening: day(2), Goal: "H", Title: "Title of c", Text: "First"},
			{Evening: day(1), Goal: "G", Title: "Title of a", URL: "https://example.com/a", Text: "Use it more"},
		}
		if !slices.EqualFunc(r.Takeaways, want, func(a, b eveningset.Written) bool {
			same := a.Evening.Equal(b.Evening)
			a.Evening, b.Evening = time.Time{}, time.Time{}
			return same && a == b
		}) {
			t.Errorf("Takeaways = %+v", r.Takeaways)
		}
	})

	t.Run("the record has the launch, the first message sent and the evenings opened, and asking launches nothing", func(t *testing.T) {
		s := open(t)
		if r, err := s.Record(ctx); err != nil || !r.Launch.IsZero() || !r.Start.IsZero() || len(r.Opened) != 0 || len(r.Takeaways) != 0 {
			t.Errorf("before any = %+v, %v", r, err)
		}
		_, err := s.Launch(ctx, hour(1, 18))
		must(t, err)
		for d := 1; d <= 3; d++ {
			save(t, s, d, "a")
			_, err := s.ClaimNotification(ctx, day(d), hour(d, 8))
			must(t, err)
		}
		if r, err := s.Record(ctx); err != nil || !r.Start.IsZero() {
			t.Errorf("claimed, and nothing sent = %+v, %v", r, err)
		}
		must(t, s.NotificationSent(ctx, day(3), hour(3, 8)))
		must(t, s.NotificationSent(ctx, day(2), hour(3, 9)))
		must(t, s.Opened(ctx, day(3), hour(3, 20)))
		must(t, s.Opened(ctx, day(1), hour(1, 20)))
		r, err := s.Record(ctx)
		if must(t, err); !r.Launch.Equal(hour(1, 18)) || !r.Start.Equal(day(2)) || !slices.EqualFunc(r.Opened, []time.Time{day(1), day(3)}, time.Time.Equal) {
			t.Errorf("record = %+v", r)
		}
	})

	t.Run("a Discovery that is Done is not archived", func(t *testing.T) {
		s := open(t)
		must(t, s.Save(ctx, eveningset.Set{Evening: day(1), BuiltAt: hour(1, 18), Items: []eveningset.Item{{Position: 1, Kind: eveningset.Discovery, Ref: "x", Title: "x"}}}))
		must(t, s.Act(ctx, eveningset.ItemID{Evening: day(1), Position: 1}, eveningset.Done, hour(1, 20)))
		if ids, err := s.ToArchive(ctx); err != nil || len(ids) != 0 {
			t.Errorf("ToArchive = %v, %v", ids, err)
		}
	})

	t.Run("the trial counts each kind of Discovery shown, and those opened", func(t *testing.T) {
		s := open(t)
		fits := func(position int, ref string) eveningset.Item {
			return eveningset.Item{Position: position, Kind: eveningset.Discovery, Ref: ref, Title: ref, GoalID: 4, Goal: "Learn"}
		}
		surprise := func(position int, ref string) eveningset.Item {
			return eveningset.Item{Position: position, Kind: eveningset.Discovery, Ref: ref, Title: ref}
		}
		for d, items := range [][]eveningset.Item{
			1: {{Position: 1, Kind: eveningset.Bookmark, Ref: "b", Title: "b", GoalID: 4, Goal: "Learn"}, fits(2, "f1"), surprise(3, "s1")},
			2: {fits(1, "f2"), surprise(2, "s2")},
			3: {surprise(1, "s3")},
			4: {fits(1, "f4"), surprise(2, "s4")}, // never shown
		} {
			if d == 0 {
				continue
			}
			must(t, s.Save(ctx, eveningset.Set{Evening: day(d), BuiltAt: hour(d, 18), Items: items}))
			if d < 4 {
				must(t, s.Opened(ctx, day(d), hour(d, 20)))
			}
		}
		for _, o := range []struct{ d, position int }{{1, 1}, {1, 3}, {2, 1}, {2, 2}, {2, 2}} {
			must(t, s.Act(ctx, eveningset.ItemID{Evening: day(o.d), Position: o.position}, eveningset.OpenOriginal, hour(o.d, 21)))
		}
		must(t, s.Act(ctx, eveningset.ItemID{Evening: day(3), Position: 1}, eveningset.Done, hour(3, 21))) // finished with, but never opened
		want := eveningset.DiscoveryTrial{Fitting: eveningset.Tally{Shown: 2, Opened: 1}, Surprise: eveningset.Tally{Shown: 3, Opened: 2}}
		if got, err := s.DiscoveryTrial(ctx); err != nil || got != want {
			t.Errorf("DiscoveryTrial = %+v, %v; want %+v", got, err, want)
		}
	})

	t.Run("answers are kept per version of the Goals", func(t *testing.T) {
		s := open(t)
		must(t, s.SaveMatch(ctx, "v1", "a", 3, hour(1, 9)))
		must(t, s.SaveMatch(ctx, "v1", "b", 0, hour(1, 9)))
		must(t, s.SaveMatch(ctx, "v2", "a", 0, hour(1, 9)))
		for version, want := range map[string]map[string]int64{"v1": {"a": 3, "b": 0}, "v2": {"a": 0}, "v3": {}} {
			got, err := s.Matches(ctx, version)
			if err != nil || len(got) != len(want) {
				t.Errorf("Matches(%s) = %v, %v", version, got, err)
			}
			for id, goal := range want {
				if m := got[id]; !m.Answered() || m.GoalID != goal || !m.At.Equal(hour(1, 9)) {
					t.Errorf("%s of %s = %+v", id, version, m)
				}
			}
		}
	})

	t.Run("a Bookmark is asked about by one at a time, and again only when it may be", func(t *testing.T) {
		s := open(t)
		claim := func(id string, at time.Time, want eveningset.Claim) {
			t.Helper()
			if got, err := s.ClaimMatch(ctx, "v1", id, at, at.Add(time.Hour), 100); err != nil || got != want {
				t.Errorf("claim of %s at %s = %v, %v; want %v", id, at.Format(time.RFC3339), got, err, want)
			}
		}
		var claimed atomic.Int32
		var wg sync.WaitGroup
		for range 12 {
			wg.Go(func() {
				if got, err := s.ClaimMatch(ctx, "v1", "a", hour(1, 9), hour(1, 10), 100); err != nil {
					t.Error(err)
				} else if got == eveningset.Claimed {
					claimed.Add(1)
				}
			})
		}
		wg.Wait()
		if calls, err := s.MatchCalls(ctx, hour(1, 9)); err != nil || calls != 1 || claimed.Load() != 1 {
			t.Errorf("claimed %d times, for %d calls, %v", claimed.Load(), calls, err)
		}
		claim("a", hour(1, 10).Add(-time.Second), eveningset.Taken)
		claim("a", hour(1, 10), eveningset.Claimed) // whoever asked never came back

		must(t, s.RetryMatch(ctx, "v1", "a", 2, hour(1, 10), hour(1, 14)))
		got, err := s.Matches(ctx, "v1")
		must(t, err)
		if m := got["a"]; m.Answered() || m.Failures != 2 || !m.At.Equal(hour(1, 10)) || !m.RetryAt.Equal(hour(1, 14)) {
			t.Errorf("after a failure = %+v", m)
		}
		claim("a", hour(1, 13), eveningset.Taken)
		claim("a", hour(1, 14), eveningset.Claimed)
		must(t, s.SaveMatch(ctx, "v1", "a", 7, hour(1, 14)))
		must(t, s.RetryMatch(ctx, "v1", "a", 3, hour(1, 14), hour(1, 14))) // late, and an answer stays
		claim("a", hour(9, 9), eveningset.Taken)
		must(t, s.RetryMatch(ctx, "v1", "b", 1, hour(1, 9), hour(1, 10))) // never claimed
		claim("b", hour(1, 9), eveningset.Taken)
	})

	t.Run("a day has only so many matching calls, however many ask at once", func(t *testing.T) {
		s := open(t)
		var claimed, none atomic.Int32
		var wg sync.WaitGroup
		for i := range 12 {
			wg.Go(func() {
				switch got, err := s.ClaimMatch(ctx, "v1", string(rune('a'+i)), hour(1, 9), hour(1, 10), 5); {
				case err != nil:
					t.Error(err)
				case got == eveningset.Claimed:
					claimed.Add(1)
				case got == eveningset.NoneLeft:
					none.Add(1)
				}
			})
		}
		wg.Wait()
		if claimed.Load() != 5 || none.Load() != 7 {
			t.Errorf("%d claimed and %d refused, want 5 and 7", claimed.Load(), none.Load())
		}
		// Refused, it was not asked about: with more calls it can be.
		got, err := s.Matches(ctx, "v1")
		if must(t, err); len(got) != 5 {
			t.Errorf("%d are being asked about", len(got))
		}
		for _, c := range []struct {
			at          time.Time
			limit, want int
			claim       eveningset.Claim
		}{{hour(1, 23), 5, 5, eveningset.NoneLeft}, {hour(1, 23), 6, 6, eveningset.Claimed}, {hour(2, 0), 5, 1, eveningset.Claimed}, {hour(3, 0), 0, 0, eveningset.NoneLeft}} {
			got, err := s.ClaimMatch(ctx, "v2", c.at.String()+string(rune('0'+c.limit)), c.at, c.at.Add(time.Hour), c.limit)
			if calls, _ := s.MatchCalls(ctx, c.at); err != nil || got != c.claim || calls != c.want {
				t.Errorf("at %s, limit %d: %v, %v, %d calls", c.at, c.limit, got, err, calls)
			}
		}
	})

	t.Run("an evening's notification is claimed once, however many ask at once", func(t *testing.T) {
		s := open(t)
		if ok, err := s.ClaimNotification(ctx, day(1), hour(1, 20)); err != nil || ok {
			t.Errorf("without a set: %v, %v", ok, err)
		}
		save(t, s, 1, "a")
		save(t, s, 2, "a")
		var claimed atomic.Int32
		var wg sync.WaitGroup
		for range 12 {
			wg.Go(func() {
				ok, err := s.ClaimNotification(ctx, day(1), hour(1, 20))
				if err != nil {
					t.Error(err)
				}
				if ok {
					claimed.Add(1)
				}
			})
		}
		wg.Wait()
		if claimed.Load() != 1 {
			t.Errorf("claimed %d times", claimed.Load())
		}
		if ok, err := s.ClaimNotification(ctx, day(2), hour(2, 20)); err != nil || !ok {
			t.Errorf("the next evening = %v, %v", ok, err)
		}
	})

	t.Run("the reminder is claimed once too, and uses the notification up", func(t *testing.T) {
		s := open(t)
		claim := func(what string, claim func(context.Context, time.Time, time.Time) (bool, error), d int, want bool) {
			t.Helper()
			if ok, err := claim(ctx, day(d), hour(d, 18)); err != nil || ok != want {
				t.Errorf("%s on day %d = %v, %v; want %v", what, d, ok, err, want)
			}
		}
		claim("a reminder without a set", s.ClaimReminder, 1, false)
		save(t, s, 1, "a")
		save(t, s, 2, "a")
		claim("the notification", s.ClaimNotification, 1, true)
		claim("the reminder after it", s.ClaimReminder, 1, true)
		claim("the reminder again", s.ClaimReminder, 1, false)
		claim("a reminder alone", s.ClaimReminder, 2, true)
		claim("the notification after that", s.ClaimNotification, 2, false)
		must(t, s.NotificationSent(ctx, day(2), hour(2, 18)))
		if n, err := s.IgnoredInARow(ctx, time.Time{}, day(3)); err != nil || n != 1 {
			t.Errorf("ignored = %d, %v", n, err)
		}
	})

	t.Run("ignored evenings are those sent and not used, in a row, since then", func(t *testing.T) {
		s := open(t)
		for d := 1; d <= 9; d++ {
			save(t, s, d, "a")
		}
		sent := func(d int) {
			t.Helper()
			_, err := s.ClaimNotification(ctx, day(d), hour(d, 20))
			must(t, err)
			must(t, s.NotificationSent(ctx, day(d), hour(d, 20)))
		}
		want := func(since time.Time, before, n int) {
			t.Helper()
			if got, err := s.IgnoredInARow(ctx, since, day(before)); err != nil || got != n {
				t.Errorf("ignored since %s, before %d: %d, %v; want %d", since, before, got, err, n)
			}
		}
		want(time.Time{}, 9, 0)
		if err := s.NotificationSent(ctx, day(1), hour(1, 20)); !errors.Is(err, eveningset.ErrNotClaimed) {
			t.Errorf("sent without a claim: %v", err)
		}
		for _, d := range []int{1, 2, 3, 5, 6} {
			sent(d)
		}
		_, err := s.ClaimNotification(ctx, day(4), hour(4, 20)) // and the send failed
		must(t, err)
		want(time.Time{}, 7, 5)
		want(time.Time{}, 6, 4)
		// Since a moment, that one included.
		want(hour(3, 20), 7, 3)
		want(hour(3, 21), 7, 2)
		// The first confirmation stays.
		must(t, s.NotificationSent(ctx, day(2), hour(8, 9)))
		want(hour(3, 21), 7, 2)

		must(t, s.Opened(ctx, day(2), hour(2, 21)))
		want(time.Time{}, 7, 3)
		// An opening on an evening that was not notified says nothing.
		must(t, s.Opened(ctx, day(4), hour(4, 21)))
		want(time.Time{}, 7, 3)
		for i, action := range []eveningset.Action{eveningset.OpenOriginal, eveningset.Skip, eveningset.Done} {
			d := []int{3, 5, 6}[i]
			must(t, s.Act(ctx, eveningset.ItemID{Evening: day(d), Position: 1}, action, hour(d, 22)))
			want(time.Time{}, 7, []int{2, 1, 0}[i])
		}
	})
}
