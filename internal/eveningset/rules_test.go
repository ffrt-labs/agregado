package eveningset_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/karakeep/karakeepfake"
)

// on is that day of December 2026, or a later month's when past 31, at 20:00
// in Berlin.
func on(day int) time.Time { return time.Date(2026, 12, day, 19, 0, 0, 0, time.UTC) }

func note(note string) func(*karakeepfake.Bookmark) {
	return func(b *karakeepfake.Bookmark) { b.Note = note }
}
func created(at time.Time) func(*karakeepfake.Bookmark) {
	return func(b *karakeepfake.Bookmark) { b.CreatedAt = at }
}

// launched is a rig whose first Evening Set was on December 1.
func launched(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	if got := r.tonight(on(1)); got.Status != eveningset.Empty {
		t.Fatalf("launch = %+v", got)
	}
	return r
}

// act does action to a Bookmark in the set of the evening of now.
func (r *rig) act(now time.Time, ref string, action eveningset.Action) {
	r.t.Helper()
	set := r.tonight(now).Set
	i := slices.IndexFunc(set.Items, func(i eveningset.Item) bool { return i.Ref == ref })
	if i < 0 {
		r.t.Fatalf("%s is not in the set of %s: %v", ref, now, refs(set.Items))
	}
	if err := r.service.Act(ctx, eveningset.ItemID{Evening: set.Evening, Position: i + 1}, action, now); err != nil {
		r.t.Fatal(err)
	}
}

// open shows the evening's set to the reader.
func (r *rig) open(now time.Time) {
	r.t.Helper()
	if err := r.service.Shown(ctx, r.tonight(now).Set, now); err != nil {
		r.t.Fatal(err)
	}
}

// activate makes a Goal active at that moment, beside those there are.
func (r *rig) activate(id int64, title string, at time.Time) {
	r.goals.List = append(r.goals.List, goals.Goal{ID: id, Text: goals.Text{Title: title, Why: "because"}, Active: true, ActivatedAt: &at})
}

func TestBookmarksSavedBeforeLaunchStartExpiredExceptWhatN8nJustSaved(t *testing.T) {
	r := newRig(t)
	launch := on(20)
	r.save("by-hand", 0, note("mine"), created(launch.AddDate(0, 0, -2)))
	r.save("n8n", 0, note("mine\n\ntodoist:1"), created(launch.AddDate(0, 0, -29)))
	r.save("n8n-old", 0, note("todoist:2"), created(launch.AddDate(0, 0, -31)))
	r.want(launch, "n8n")
	r.save("after", 0, note(""), created(launch.Add(time.Hour)))
	r.want(on(21), "after", "n8n")
	// They start as new: their 30 days count from the launch.
	r.want(on(49), "after", "n8n")
	r.want(on(50), "after")
	r.want(on(51))
	for _, id := range []string{"by-hand", "n8n-old", "n8n", "after"} {
		if r.karakeep.Archived(id) {
			t.Errorf("%s was archived when it Expired", id)
		}
	}
}

func TestABookmarkExpiresAfter30DaysWithoutAGoal(t *testing.T) {
	r := launched(t)
	r.activate(1, "sailing", on(1))
	r.save("plain", 0, created(on(2)))
	r.save("sailing", 0, created(on(2)))
	r.want(on(31), "sailing", "plain")
	r.want(on(32), "sailing")
	r.want(on(90), "sailing")
	// Its Goal is gone, and its 30 days have passed.
	r.goals.List = nil
	r.want(on(91))
}

func TestABookmarkTheModelWasNotAskedAboutDoesNotExpireYet(t *testing.T) {
	r := launched(t)
	r.activate(1, "sailing", on(1))
	r.save("sailing", 0, created(on(2)))
	r.matcher.err = errors.New("out of quota")
	r.want(on(31), "sailing")
	r.want(on(40)) // it may match, so it is not offered as if it did not
	r.matcher.err = nil
	r.want(on(41), "sailing")
}

func TestABookmarkExpiresAfterThreeSkipsWithOrWithoutAGoal(t *testing.T) {
	r := launched(t)
	r.activate(1, "sailing", on(1))
	r.save("sailing", 0, created(on(2)))
	r.save("plain", 0, created(on(2)))
	for day := 3; day <= 5; day++ {
		r.want(on(day), "sailing", "plain")
		r.act(on(day), "sailing", eveningset.Skip)
		r.act(on(day), "sailing", eveningset.Skip) // once an evening
		if day < 5 {
			r.act(on(day), "plain", eveningset.Skip)
		}
	}
	r.want(on(6), "plain")
	if r.karakeep.Archived("sailing") {
		t.Error("it was archived")
	}
}

func TestSavingALinkAgainStartsItOver(t *testing.T) {
	again := func(r *rig, id, note string) {
		r.karakeep.Change(id, func(b *karakeepfake.Bookmark) { b.Note, b.Archived = note, false })
	}
	t.Run("after 30 days", func(t *testing.T) {
		r := launched(t)
		r.save("a", 0, note("todoist:1"), created(on(2)))
		r.want(on(3), "a")
		r.want(on(40))
		again(r, "a", "todoist:1\n\ntodoist:2")
		r.want(on(41), "a")
		r.want(on(70), "a")
		r.want(on(71))
	})
	t.Run("before they passed", func(t *testing.T) {
		r := launched(t)
		r.save("a", 0, note("mine"), created(on(2)))
		r.want(on(3), "a")
		again(r, "a", "mine\n\ntodoist:2")
		r.want(on(20), "a")
		r.want(on(49), "a")
		r.want(on(50))
	})
	t.Run("after three skips, which count again from none", func(t *testing.T) {
		r := launched(t)
		r.save("a", 0, note("todoist:1"), created(on(2)))
		for day := 3; day <= 5; day++ {
			r.act(on(day), "a", eveningset.Skip)
		}
		r.want(on(6))
		again(r, "a", "todoist:1\n\ntodoist:2")
		for day := 7; day <= 9; day++ {
			r.act(on(day), "a", eveningset.Skip)
		}
		r.want(on(10))
	})
	t.Run("after it was read", func(t *testing.T) {
		r := launched(t)
		r.save("a", 0, note("todoist:1"), created(on(2)))
		r.act(on(3), "a", eveningset.Done)
		r.want(on(40))
		again(r, "a", "todoist:1\n\ntodoist:2")
		r.want(on(41), "a")
	})
	t.Run("when it was read before launch", func(t *testing.T) {
		r := newRig(t)
		r.save("a", 0, note("todoist:1"), created(on(-300)), func(b *karakeepfake.Bookmark) { b.Archived = true })
		r.want(on(1))
		again(r, "a", "todoist:1\n\ntodoist:2")
		r.want(on(2), "a")
		r.want(on(32))
	})
	t.Run("when it Expired at launch", func(t *testing.T) {
		r := newRig(t)
		r.save("a", 0, note("mine"), created(on(-300)))
		r.want(on(1))
		again(r, "a", "mine\n\ntodoist:2")
		r.want(on(2), "a")
	})
	// A Done that Karakeep has not heard of must not archive the new save.
	t.Run("before Karakeep heard it was read", func(t *testing.T) {
		r := launched(t)
		r.save("a", 0, note("todoist:1"), created(on(2)))
		r.tonight(on(3))
		r.karakeep.SetDown(true)
		r.act(on(3), "a", eveningset.Done)
		r.karakeep.SetDown(false)
		again(r, "a", "todoist:1\n\ntodoist:2")
		r.want(on(4), "a")
		if r.karakeep.Archived("a") {
			t.Error("the new save was archived")
		}
		r.act(on(4), "a", eveningset.Done)
		if !r.karakeep.Archived("a") {
			t.Error("Done again did not archive it")
		}
	})
}

func TestANewGoalBringsBackAMatchingExpiredBookmarkOnceAndOnePerSet(t *testing.T) {
	r := newRig(t)
	for i, title := range []string{"sailing one", "sailing two", "other"} {
		r.save(title, i, note(""))
	}
	r.want(on(1)) // all from before launch
	r.activate(2, "sailing", on(1).Add(time.Hour))
	r.save("new sailing", 0, created(on(1).Add(2*time.Hour)))
	r.match(on(1).Add(3 * time.Hour))
	r.want(on(2), "new sailing", "sailing two")
	// Nobody saw that set, so it did not come back yet.
	r.want(on(3), "new sailing", "sailing two")
	r.open(on(3))
	r.want(on(4), "new sailing", "sailing one")
	r.open(on(4))
	r.want(on(5), "new sailing")
	// The same Goal, Parked and made active again, is not a new one.
	r.goals.List = nil
	r.want(on(6), "new sailing")
	r.activate(2, "sailing", on(6))
	r.want(on(7), "new sailing")
	// Another one is.
	r.goals.List = nil
	r.activate(3, "two", on(7).Add(time.Hour))
	r.match(on(7).Add(2 * time.Hour))
	r.want(on(8), "sailing two", "new sailing")
}

// The Goals are set before the first evening, and most links are older.
func TestGoalsActiveAtTheLaunchBringBackWhatWasSavedBeforeIt(t *testing.T) {
	r := newRig(t)
	r.activate(1, "sailing", on(-10))
	r.activate(2, "chess", on(-9))
	for i, title := range []string{"old chess", "old sailing", "other"} {
		r.save(title, i, note(""), created(on(-300+i)))
	}
	r.match(on(1).Add(-8 * time.Hour)) // polled since the morning
	r.want(on(1), "old sailing")
	r.open(on(1))
	r.act(on(1), "old sailing", eveningset.Skip)
	r.want(on(2), "old chess")
	r.open(on(2))
	r.want(on(3)) // each came back once
	// Another Goal, later, can bring one back again.
	r.activate(3, "old", on(3).Add(time.Hour))
	r.goals.List = r.goals.List[2:]
	r.match(on(3).Add(2 * time.Hour))
	r.want(on(4), "old sailing")
}

// What was new at the launch and Skipped three times stays away.
func TestAGoalActiveAtTheLaunchDoesNotBringBackWhatExpiredSince(t *testing.T) {
	r := newRig(t)
	r.activate(1, "sailing", on(-10))
	r.save("sailing", 0, created(on(-5)))
	for day := 1; day <= 3; day++ {
		r.act(on(day), "sailing", eveningset.Skip)
	}
	r.want(on(4))
}

func TestWhatWasBroughtBackCanBeReadLikeAnyOther(t *testing.T) {
	r := newRig(t)
	r.save("sailing", 0, note(""))
	r.want(on(1))
	r.activate(1, "sailing", on(1).Add(time.Hour))
	r.match(on(2).Add(-time.Hour))
	r.open(on(2))
	items := r.tonight(on(2)).Set.Items
	if len(items) != 1 || !items[0].BroughtBack || items[0].Goal != "sailing" {
		t.Fatalf("items = %+v", items)
	}
	r.act(on(2), "sailing", eveningset.Done)
	if !r.karakeep.Archived("sailing") {
		t.Error("not archived")
	}
}

// Done offline before the link was saved again, and sent after.
func TestALateDoneLeavesWhatWasSavedAgainSince(t *testing.T) {
	r := launched(t)
	r.save("a", 0, note("todoist:1"), created(on(2)))
	first := r.tonight(on(3)).Evening
	r.karakeep.Change("a", func(b *karakeepfake.Bookmark) { b.Note = "todoist:1\n\ntodoist:2" })
	r.want(on(4), "a")
	if err := r.service.Act(ctx, eveningset.ItemID{Evening: first, Position: 1}, eveningset.Done, on(4)); err != nil {
		t.Fatal(err)
	}
	if waiting := r.tonight(on(4)).Set.Waiting(); len(waiting) != 1 || r.karakeep.Archived("a") {
		t.Errorf("waiting = %+v, archived %v", waiting, r.karakeep.Archived("a"))
	}
	r.want(on(5), "a")
	r.act(on(5), "a", eveningset.Done)
	if !r.karakeep.Archived("a") {
		t.Error("its own Done did not archive it")
	}
}
