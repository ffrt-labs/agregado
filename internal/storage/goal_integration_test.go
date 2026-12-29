//go:build integration

package storage

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/felipeafreitas/agregado/internal/goals"
)

func goalText(title string) goals.Text { return goals.Text{Title: title, Why: "Because " + title} }

// addGoals stores one Goal per title, in order, asking for each to be active.
func addGoals(t *testing.T, repo *GoalRepo, titles ...string) []goals.Goal {
	t.Helper()
	var out []goals.Goal
	for _, title := range titles {
		g, err := repo.Add(context.Background(), goalText(title), true)
		if err != nil {
			t.Fatalf("add %q: %v", title, err)
		}
		out = append(out, g)
	}
	return out
}

func allGoals(t *testing.T, repo *GoalRepo) goals.List {
	t.Helper()
	list, err := repo.Goals(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func goalNamed(t *testing.T, repo *GoalRepo, title string) goals.Goal {
	t.Helper()
	for _, g := range allGoals(t, repo) {
		if g.Title == title {
			return g
		}
	}
	t.Fatalf("no Goal %q", title)
	return goals.Goal{}
}

func activeTitles(list goals.List) []string {
	titles := []string{}
	for _, g := range list.Active() {
		titles = append(titles, g.Title)
	}
	return titles
}

func TestAFourthGoalIsKeptParked(t *testing.T) {
	ctx := context.Background()
	repo := NewGoalRepo(migratedDB(t))
	if list := allGoals(t, repo); len(list) != 0 {
		t.Fatalf("Goals before any = %+v", list)
	}
	if g, err := repo.Add(ctx, goalText("later"), false); err != nil || g.Active || g.ActivatedAt != nil || g.ID == 0 {
		t.Fatalf("added Parked = %+v, %v", g, err)
	}
	added := addGoals(t, repo, "a", "b", "c", "d")
	if !added[2].Active || added[2].ActivatedAt == nil || added[3].Active || added[3].ActivatedAt != nil {
		t.Fatalf("third = %+v, fourth = %+v", added[2], added[3])
	}
	list := allGoals(t, repo)
	if got := activeTitles(list); len(list) != 5 || !equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("Goals = %+v", list)
	}
	if g := goalNamed(t, repo, "a"); g.Text != goalText("a") {
		t.Errorf("a reads back as %+v", g)
	}
}

func TestMakingAFourthGoalActiveNeedsOneParked(t *testing.T) {
	ctx := context.Background()
	repo := NewGoalRepo(migratedDB(t))
	g := addGoals(t, repo, "a", "b", "c", "d")
	if err := repo.Activate(ctx, g[3].ID, 0); !errors.Is(err, goals.ErrFull) {
		t.Fatalf("activate a fourth = %v, want ErrFull", err)
	}
	if err := repo.Activate(ctx, g[3].ID, g[1].ID); err != nil {
		t.Fatal(err)
	}
	if got := activeTitles(allGoals(t, repo)); !equal(got, []string{"a", "c", "d"}) {
		t.Fatalf("active = %v", got)
	}
	// A second tap parks nothing more, and is not a new activation.
	first := goalNamed(t, repo, "d")
	if err := repo.Activate(ctx, g[3].ID, g[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := activeTitles(allGoals(t, repo)); !equal(got, []string{"a", "c", "d"}) {
		t.Fatalf("active after a second tap = %v", got)
	}
	if again := goalNamed(t, repo, "d"); !again.ActivatedAt.Equal(*first.ActivatedAt) {
		t.Errorf("a second tap moved activated_at from %v to %v", first.ActivatedAt, again.ActivatedAt)
	}
	// The one to Park is Parked already, so no place is free: nothing changes.
	if err := repo.Activate(ctx, g[1].ID, g[1].ID); !errors.Is(err, goals.ErrFull) {
		t.Errorf("activate in its own place = %v, want ErrFull", err)
	}
	if err := repo.Activate(ctx, 999, g[0].ID); !errors.Is(err, goals.ErrNotFound) {
		t.Errorf("activate no Goal = %v, want ErrNotFound", err)
	}
	if got := activeTitles(allGoals(t, repo)); !equal(got, []string{"a", "c", "d"}) {
		t.Fatalf("active after refusals = %v", got)
	}
}

// When a Goal last became active outlives being Parked, and moves only when
// it becomes active again: Expired Bookmarks come back by it.
func TestAGoalKeepsWhenItLastBecameActive(t *testing.T) {
	ctx := context.Background()
	repo := NewGoalRepo(migratedDB(t))
	id := addGoals(t, repo, "a")[0].ID
	first := goalNamed(t, repo, "a").ActivatedAt
	version := allGoals(t, repo).Version()

	if err := repo.Reword(ctx, id, goals.Text{Title: "a", Why: "a new reason"}); err != nil {
		t.Fatal(err)
	}
	if g := goalNamed(t, repo, "a"); g.Why != "a new reason" || !g.Active || !g.ActivatedAt.Equal(*first) {
		t.Errorf("reworded = %+v", g)
	}
	if allGoals(t, repo).Version() == version {
		t.Error("rewording an active Goal kept the version")
	}
	if err := repo.Park(ctx, id); err != nil {
		t.Fatal(err)
	}
	if g := goalNamed(t, repo, "a"); g.Active || g.ActivatedAt == nil || !g.ActivatedAt.Equal(*first) {
		t.Errorf("Parked = %+v", g)
	}
	if err := repo.Activate(ctx, id, 0); err != nil {
		t.Fatal(err)
	}
	if g := goalNamed(t, repo, "a"); !g.Active || !g.ActivatedAt.After(*first) {
		t.Errorf("active again = %+v, first active %v", g, first)
	}
}

func TestRemovingAGoalFreesItsPlace(t *testing.T) {
	ctx := context.Background()
	repo := NewGoalRepo(migratedDB(t))
	g := addGoals(t, repo, "a", "b", "c")
	if err := repo.Remove(ctx, g[0].ID); err != nil {
		t.Fatal(err)
	}
	if d := addGoals(t, repo, "d")[0]; !d.Active {
		t.Error("the freed place was not used")
	}
	if got := activeTitles(allGoals(t, repo)); !equal(got, []string{"b", "c", "d"}) {
		t.Errorf("active = %v", got)
	}
	for name, err := range map[string]error{
		"remove": repo.Remove(ctx, g[0].ID),
		"park":   repo.Park(ctx, g[0].ID),
		"reword": repo.Reword(ctx, g[0].ID, goalText("x")),
	} {
		if !errors.Is(err, goals.ErrNotFound) {
			t.Errorf("%s a removed Goal = %v, want ErrNotFound", name, err)
		}
	}
}

func TestGoalsAddedAtOnceNeverMakeAFourthActive(t *testing.T) {
	db := migratedDB(t)
	repo := NewGoalRepo(db)
	// Many rounds on open connections, so that the adds do overlap.
	for range 20 {
		exec(t, db, `DELETE FROM goals`)
		var wg sync.WaitGroup
		for _, title := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
			wg.Go(func() {
				if _, err := repo.Add(context.Background(), goalText(title), true); err != nil {
					t.Errorf("add %q: %v", title, err)
				}
			})
		}
		wg.Wait()
		if list := allGoals(t, repo); len(list) != 8 || len(list.Active()) != goals.MaxActive {
			t.Fatalf("%d Goals, %d active", len(list), len(list.Active()))
		}
	}
}

// The limit holds whoever writes the table.
func TestTheDatabaseRefusesAFourthActiveGoal(t *testing.T) {
	db := migratedDB(t)
	addGoals(t, NewGoalRepo(db), "a", "b", "c", "d")
	for slot := range 5 {
		if _, err := db.pool.Exec(context.Background(),
			`UPDATE goals SET active_slot = $1, activated_at = NOW() WHERE title = 'd'`, slot); err == nil {
			t.Errorf("slot %d took a fourth active Goal", slot)
		}
	}
}
