package eveningset_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

func TestATakeawayIsOneLineOfTheReadersWords(t *testing.T) {
	r := launched(t)
	r.activate(1, "sailing", on(1))
	r.save("sailing", 0, created(on(2)))
	r.save("plain", 0, created(on(2)))
	tonight := r.tonight(on(3))
	if a, b := tonight.Set.Items[0], tonight.Set.Items[1]; !a.AsksTakeaway() || b.AsksTakeaway() || (eveningset.Item{Kind: eveningset.Discovery, GoalID: 1}).AsksTakeaway() {
		t.Error("only a Bookmark that matches a Goal asks for a Takeaway")
	}
	for text, want := range map[string]error{" \n ": eveningset.ErrTakeaway, strings.Repeat("é", eveningset.MaxTakeaway+1): eveningset.ErrTakeaway,
		strings.Repeat("é", eveningset.MaxTakeaway): nil, " Reef early,\r\nbefore the\x00 wind ": nil} {
		if err := r.service.Takeaway(ctx, eveningset.ItemID{Evening: tonight.Evening, Position: 1}, text, on(3)); !errors.Is(err, want) {
			t.Errorf("%.10q = %v", text, err)
		}
	}
	if err := r.service.Takeaway(ctx, eveningset.ItemID{Evening: tonight.Evening, Position: 1}, " Reef early,\r\nbefore the\x00 wind ", on(3)); err != nil {
		t.Fatal(err)
	}
	item, err := r.service.Item(ctx, eveningset.ItemID{Evening: tonight.Evening, Position: 1})
	if err != nil || item.Takeaway != "Reef early, before the wind" {
		t.Errorf("item = %+v, %v", item, err)
	}
	for _, position := range []int{0, 3} {
		if _, err := r.service.Item(ctx, eveningset.ItemID{Evening: tonight.Evening, Position: position}); !errors.Is(err, eveningset.ErrNoItem) {
			t.Errorf("item %d = %v", position, err)
		}
	}
	if err := r.service.Takeaway(ctx, eveningset.ItemID{Evening: tonight.Evening, Position: 2}, "x", on(3)); !errors.Is(err, eveningset.ErrNoItem) {
		t.Errorf("on one that matches no Goal = %v", err)
	}
}

func TestTheTrialCountsItsWeeksFromTheFirstMessageSent(t *testing.T) {
	r := newRig(t)
	if trial, err := r.service.Trial(ctx, on(1)); err != nil || len(trial.Weeks) != 0 {
		t.Fatalf("before any = %+v, %v", trial, err)
	}
	launch := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC) // 02:00, still the 1st
	r.activate(1, "a", launch)
	r.save("a", 1)
	r.save("b", 2)
	r.tonight(launch)
	if trial, err := r.service.Trial(ctx, launch); err != nil || len(trial.Weeks) != 0 {
		t.Fatalf("a set nobody was told of = %+v, %v", trial, err)
	}
	if _, err := r.store.ClaimNotification(ctx, eveningset.Evening(launch), launch); err != nil {
		t.Fatal(err)
	}
	if err := r.store.NotificationSent(ctx, eveningset.Evening(launch), launch); err != nil {
		t.Fatal(err)
	}
	for _, day := range []int{1, 2, 7, 8, 21} {
		at := on(day)
		if day == 1 {
			at = launch
		}
		r.open(at)
		r.open(at)
	}
	evening := func(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }
	// Written on the 7th, sent on the 9th: it counts for its own evening.
	for range 2 {
		if err := r.service.Takeaway(ctx, eveningset.ItemID{Evening: evening(7), Position: 1}, "Use it", on(9)); err != nil {
			t.Fatal(err)
		}
	}
	trial, err := r.service.Trial(ctx, on(21))
	if err != nil {
		t.Fatal(err)
	}
	want := []eveningset.Week{
		{From: evening(1), To: evening(7), Evenings: [7]bool{0: true, 1: true, 6: true}, Takeaways: 1},
		{From: evening(8), To: evening(14), Evenings: [7]bool{0: true}},
		{From: evening(15), To: evening(21), Evenings: [7]bool{6: true}},
	}
	if !slices.Equal(trial.Weeks, want) || trial.Weeks[0].Opened() != 3 || len(trial.Takeaways) != 1 {
		t.Errorf("trial = %+v", trial)
	}
	if trial, _ = r.service.Trial(ctx, on(22)); len(trial.Weeks) != 4 || trial.Weeks[3].Opened() != 0 {
		t.Errorf("a week with nothing in it = %+v", trial.Weeks)
	}
}
