package eveningset_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/karakeep"
)

// shelf is a Karakeep in memory, without HTTP: a fortnight lists it thousands
// of times.
type shelf struct {
	mu       sync.Mutex
	saved    []karakeep.Bookmark
	archived map[string]bool
}

func (s *shelf) save(id, title, note string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, karakeep.Bookmark{ID: id, URL: "https://example.com/" + id, Title: title, Description: "About " + title, Note: note, CreatedAt: at,
		UntrustedHTML: "<p>The copy of " + title + "</p>"})
}

func (s *shelf) Unarchived(context.Context, string) (karakeep.Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return karakeep.Page{Bookmarks: slices.DeleteFunc(slices.Clone(s.saved), func(b karakeep.Bookmark) bool { return s.archived[b.ID] })}, nil
}

func (s *shelf) Bookmark(_ context.Context, id string) (karakeep.Bookmark, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.saved {
		if b.ID == id {
			return b, nil
		}
	}
	return karakeep.Bookmark{}, karakeep.ErrNotFound
}

func (s *shelf) Archive(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.archived[id] = true
	return nil
}

// moody is a model that fails every eighth call, always on some Bookmarks, and
// on all of them during an outage, and that takes every tenth call's time until
// it is let go.
type moody struct {
	mu       sync.Mutex
	now      time.Time
	down     func(time.Time) bool
	n        int
	calls    map[time.Time]int // by UTC day, as Workers AI counts
	answered map[string]int
	hold     chan struct{}
	held     int
}

func (m *moody) MatchGoal(_ context.Context, title, _ string, active goals.List) (int64, error) {
	m.mu.Lock()
	m.n++
	n, now, hold := m.n, m.now, m.hold
	m.calls[eveningset.MatchDay(now)]++
	slow := n%10 == 0
	if slow {
		m.held++
	}
	m.mu.Unlock()
	if slow {
		<-hold
	}
	if m.down(now) || n%8 == 0 || strings.Contains(title, "cursed") {
		return 0, errors.New("no answer")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.answered[title]++
	for _, g := range active {
		if strings.Contains(title, g.Title) {
			return g.ID, nil
		}
	}
	return 0, nil
}

// The first fortnight as it will be: 700 old Bookmarks and a few new ones a
// week, three Goals set before the first evening, a poll every five minutes, and
// a model that is slow and sometimes fails. Run with -v to read it.
func TestTheFirstFortnight(t *testing.T) {
	const old = 700
	start := time.Date(2027, 1, 4, 8, 0, 0, 0, time.UTC) // a Monday, 09:00 in Berlin
	outage := func(at time.Time) bool {
		return !at.Before(start.Add(3*24*time.Hour+15*time.Hour)) && at.Before(start.Add(4*24*time.Hour+3*time.Hour)) // Thursday 00:00 to 12:00
	}
	karakeep := &shelf{archived: map[string]bool{}}
	for i := range old {
		title := fmt.Sprintf("old %03d", i)
		switch {
		case i < 3:
			title += " cursed" // the newest three: as many as an outage takes
		case i%20 == 5:
			title += " " + []string{"sailing", "chess", "bread"}[i/20%3]
		}
		karakeep.save(title, title, "", start.AddDate(0, 0, -40-2*i))
	}
	fresh := map[int]string{0: "new A chess", 1: "new B", 3: "new C cursed", 6: "new D bread", 8: "new E", 10: "new F sailing", 13: "new G"}

	model := &moody{down: outage, calls: map[time.Time]int{}, answered: map[string]int{}, hold: make(chan struct{})}
	r := newNotifyRig(t, "https://agregado.example")
	for i, title := range []string{"sailing", "chess", "bread"} {
		r.activate(int64(i+1), title, start.Add(-time.Duration(i+1)*time.Hour))
	}
	r.config.Bookmarks, r.config.Matcher, r.config.MatchBudget = karakeep, model, 20*time.Millisecond
	r.service = eveningset.New(r.config)
	r.notifier = eveningset.NewNotifier(r.service, r.store, r.settings, "https://agregado.example")

	// poll is n8n's, and lets go of what was slow two polls ago.
	polls, notified := 0, 0
	poll := func(now time.Time) {
		model.mu.Lock()
		model.now = now
		if polls++; polls%3 == 0 && model.held > 0 {
			close(model.hold)
			model.hold, model.held = make(chan struct{}), 0
		}
		model.mu.Unlock()
		if w := r.post("", "secret", now); strings.Contains(w.Body.String(), `"due":true`) {
			notified++
		} else if w.Code != 200 {
			t.Fatalf("poll at %s = %d", now, w.Code)
		}
		slow, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		r.service.Wait(slow)
	}

	var table strings.Builder
	fmt.Fprintf(&table, "\n%-10s %5s %5s %5s  %s\n", "evening", "calls", "old", "new", "set (* brought back)")
	broughtBack := map[string]bool{}
	now := start
	for day := range 14 {
		evening := eveningset.Evening(now)
		for ; !now.After(berlinAt(evening, 21, 30)); now = now.Add(5 * time.Minute) {
			if title, ok := fresh[day]; ok && now.Equal(berlinAt(evening, 12, 0)) {
				karakeep.save(title, title, "todoist:"+fmt.Sprint(day), now)
			}
			poll(now)
		}
		matches, _ := r.store.Matches(ctx, r.goals.Version())
		counts := map[bool]int{}
		for id, m := range matches {
			if m.Answered() {
				counts[strings.HasPrefix(id, "old")]++
			}
		}
		// The reader opens it, and finishes the first two.
		tonight, err := r.service.Tonight(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.service.Shown(ctx, tonight.Set, now); err != nil {
			t.Fatal(err)
		}
		var line []string
		back := 0
		for i, item := range tonight.Set.Items {
			name := item.Title
			if item.BroughtBack {
				back++
				name += "*"
				if broughtBack[item.Ref] {
					t.Errorf("%s came back twice", item.Title)
				}
				broughtBack[item.Ref] = true
			}
			if item.GoalID != 0 {
				name += " (Goal)"
			}
			line = append(line, name)
			if i < 2 {
				if err := r.service.Act(ctx, eveningset.ItemID{Evening: evening, Position: item.Position}, eveningset.Done, now); err != nil {
					t.Fatal(err)
				}
			}
		}
		if back != 1 {
			t.Errorf("%s: %d brought back, want one from the first evening on", evening.Format(time.DateOnly), back)
		}
		for ; eveningset.Evening(now).Equal(evening); now = now.Add(5 * time.Minute) {
			poll(now)
		}
		fmt.Fprintf(&table, "%-10s %5d %5d %5d  %s\n", evening.Format("Mon Jan 2"), model.calls[evening], counts[true], counts[false], strings.Join(line, ", "))
	}
	close(model.hold)
	r.service.Wait(ctx)
	t.Log(table.String())

	for day, n := range model.calls {
		if n > eveningset.MaxMatchCallsPerDay {
			t.Errorf("%d calls on %s", n, day.Format(time.DateOnly))
		}
	}
	for title, n := range model.answered {
		if n > 1 {
			t.Errorf("%s was answered %d times", title, n)
		}
	}
	// The first day starts after its message, and gets the reminder; the reader
	// opens each set after six, so every day has one.
	if notified < 14 {
		t.Errorf("notified %d times in 14 evenings", notified)
	}
	// 115 a day less the failures: all but the few that always fail, in two weeks.
	matches, _ := r.store.Matches(ctx, r.goals.Version())
	matched := 0
	for id, m := range matches {
		if strings.HasPrefix(id, "old") && m.Answered() {
			matched++
		}
	}
	if t.Logf("after two weeks %d of the %d old ones are matched", matched, old); matched < old*9/10 {
		t.Error("too few")
	}
	for _, title := range slices.Sorted(maps.Values(fresh)) {
		if !strings.Contains(title, "cursed") && model.answered[title] != 1 {
			t.Errorf("%s was answered %d times, want once", title, model.answered[title])
		}
	}
	if m := matches["old 000 cursed"]; m.Failures < 2 {
		t.Errorf("a Bookmark that always fails = %+v", m)
	}
}

// berlinAt is a time of an evening in winter.
func berlinAt(evening time.Time, hour, minute int) time.Time {
	return evening.Add(time.Duration(hour-1)*time.Hour + time.Duration(minute)*time.Minute)
}
