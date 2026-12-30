package eveningset_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/karakeep/karakeepfake"
)

// count is how often title was asked about.
func count(asked []string, title string) int {
	n := 0
	for _, a := range asked {
		if a == title {
			n++
		}
	}
	return n
}

// pollFor polls every five minutes, as n8n does.
func (r *rig) pollFor(from time.Time, d time.Duration) {
	for now := from; now.Before(from.Add(d)); now = now.Add(5 * time.Minute) {
		r.poll(now)
	}
}

// old saves a Bookmark long before the launch, by hand: it starts Expired.
func (r *rig) old(title string, day int) { r.save(title, 0, note(""), created(on(day))) }

func TestPollsAskFirstAboutWhatCanBeOfferedThenAboutWhatExpiredTheNewestFirst(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing")
	r.old("old one", -200)
	r.old("old two", -100)
	r.save("new one", 0, created(on(1)))
	r.save("new two", 0, created(on(2)))
	r.poll(on(3))
	r.poll(on(3).Add(5 * time.Minute))
	r.poll(on(3).Add(10 * time.Minute))
	if want := []string{"new two", "new one", "old two", "old one"}; !slices.Equal(r.matcher.calls(), want) {
		t.Errorf("asked about %v, want %v", r.matcher.calls(), want)
	}
	if at, _ := r.store.Launch(ctx, on(9)); !at.Equal(on(9)) {
		t.Errorf("a poll launched the Evening Set at %v", at)
	}
}

func TestAPollMakesAFewCallsAndADayNeverMoreThanItsShare(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing")
	for i := range 2 * eveningset.MaxMatchCallsPerDay {
		r.old(fmt.Sprint("old ", i), -100-i)
	}
	midnight := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	r.poll(midnight)
	if n := len(r.matcher.calls()); n != eveningset.MatchesPerPoll {
		t.Errorf("one poll asked %d times", n)
	}
	r.pollFor(midnight, 15*time.Hour)
	if n := len(r.matcher.calls()); n != eveningset.MaxMatchCallsPerDay-eveningset.KeptForNew {
		t.Errorf("asked about Expired Bookmarks %d times", n)
	}
	// What is saved that day still has its calls, and no more than those.
	for i := range 2 * eveningset.KeptForNew {
		r.save(fmt.Sprint("new ", i), i)
	}
	r.pollFor(midnight.Add(15*time.Hour), 9*time.Hour)
	asked := r.matcher.calls()
	if len(asked) != eveningset.MaxMatchCallsPerDay || strings.HasPrefix(asked[len(asked)-1], "old") {
		t.Errorf("asked %d times by the end of the day, last about %q", len(asked), asked[len(asked)-1])
	}
	r.poll(midnight.Add(24 * time.Hour))
	if n := len(r.matcher.calls()); n != eveningset.MaxMatchCallsPerDay+eveningset.MatchesPerPoll {
		t.Errorf("the next day began with %d more", n-eveningset.MaxMatchCallsPerDay)
	}
}

// Three of them are as many as an outage takes, and they are the newest.
func TestAFewBookmarksTheModelFailsOnNeverHoldUpTheRest(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing")
	r.matcher.failing = []string{"bad 1", "bad 2", "bad 3"}
	for i, title := range []string{"old sailing", "sailing", "a", "b", "bad 1", "bad 2", "bad 3"} {
		r.save(title, 0, created(on(i-20)))
	}
	r.old("old sailing", -300)
	r.pollFor(on(1), 24*time.Hour)
	asked := r.matcher.calls()
	for _, title := range []string{"a", "b", "sailing"} {
		if count(asked, title) != 1 {
			t.Errorf("%s was asked about %d times", title, count(asked, title))
		}
	}
	r.pollFor(on(2), 6*24*time.Hour)
	asked = r.matcher.calls()
	for _, title := range r.matcher.failing {
		if n := count(asked, title); n < 3 || n > 7 {
			t.Errorf("%s was asked about %d times in a week", title, n)
		}
	}
	matches, _ := r.store.Matches(ctx, r.goals.Version())
	if m := matches["bad 1"]; m.Answered() || m.Failures < 3 {
		t.Errorf("bad 1 = %+v", m)
	}
}

func TestABookmarkThatFailsWaitsLongerEachTime(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing")
	r.save("bad", 0)
	r.matcher.failing = []string{"bad"}
	var hours []int
	for h := range 24 * 14 {
		before := len(r.matcher.calls())
		r.poll(on(1).Add(time.Duration(h) * time.Hour))
		if len(r.matcher.calls()) > before {
			hours = append(hours, h)
		}
	}
	// 1, 4, 16, 64 hours later, then a week at most.
	if want := []int{0, 1, 5, 21, 85, 253}; !slices.Equal(hours, want) {
		t.Errorf("asked at hours %v, want %v", hours, want)
	}
	// The other Goals are another question.
	r.goals.set("chess")
	before := len(r.matcher.calls())
	if r.poll(on(16)); len(r.matcher.calls()) != before+1 {
		t.Error("not asked about for the new Goals")
	}
}

func TestAnOutageEndsTheRunAndIsNobodysFault(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing")
	for i := range 12 {
		r.save(fmt.Sprint("b", i), i)
	}
	r.matcher.err = errors.New("out of quota")
	r.pollFor(on(1), 24*time.Hour)
	// Three times to see it, then once an hour.
	if n := len(r.matcher.calls()); n != 3+23 {
		t.Errorf("a model that is down was asked %d times in a day", n)
	}
	matches, _ := r.store.Matches(ctx, r.goals.Version())
	for id, m := range matches {
		if m.Failures != 0 {
			t.Errorf("%s is blamed: %+v", id, m)
		}
	}
	// A page view during it does not wait for the model either.
	r.tonight(on(1).Add(23 * time.Hour))
	r.matcher.err = nil
	r.pollFor(on(3), 3*time.Hour)
	matches, _ = r.store.Matches(ctx, r.goals.Version())
	if len(matches) != 12 {
		t.Errorf("%d known after the outage", len(matches))
	}
	for id, m := range matches {
		if !m.Answered() {
			t.Errorf("%s has no answer after the outage: %+v", id, m)
		}
	}
}

// What was saved during an outage is not left for after the old ones.
func TestAfterAnOutageTheNewOnesComeBeforeTheExpired(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing")
	for i := range 60 {
		r.old(fmt.Sprint("old ", i), -100-i)
	}
	for i := range 3 {
		r.save(fmt.Sprint("new ", i), i)
	}
	r.matcher.err = errors.New("out of quota")
	r.poll(on(1))
	r.matcher.err = nil
	r.poll(on(1).Add(time.Hour))
	r.poll(on(1).Add(65 * time.Minute))
	asked := r.matcher.calls()
	if got, want := asked[len(asked)-3:], []string{"new 2", "new 1", "new 0"}; !slices.Equal(got, want) {
		t.Errorf("asked about %v after the outage, want %v", got, want)
	}
}

func TestABuildDoesNotWaitForASlowModelAndKeepsItsAnswer(t *testing.T) {
	r := newRig(t, func(c *eveningset.Config) { c.MatchBudget = 30 * time.Millisecond })
	r.goals.set("a")
	answer := make(chan struct{})
	r.matcher.before = func(ctx context.Context) {
		select {
		case <-answer:
		case <-ctx.Done():
			t.Error("a call that was made was cut off")
		}
	}
	r.save("a", 1)
	r.save("b", 2)
	start := time.Now()
	r.want(berlin(2, 20), "b", "a")
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the set took %v", took)
	}
	close(answer)
	r.service.Wait(ctx)
	r.want(berlin(3, 20), "a", "b")
	if n := len(r.matcher.calls()); n != 2 {
		t.Errorf("asked %d times, want 2", n)
	}
}

func TestABuildAsksOnlyAboutTheFewItCouldOffer(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing")
	for i := range 9 {
		r.save(fmt.Sprint("new ", i), i)
	}
	r.old("old sailing", -100)
	r.tonight(on(1))
	asked := r.matcher.calls()
	slices.Sort(asked)
	if want := []string{"new 4", "new 5", "new 6", "new 7", "new 8"}; !slices.Equal(asked, want) {
		t.Errorf("asked about %v, want %v", asked, want)
	}
}

// Polls, page views and a slow model all at once.
func TestNobodyAsksTwiceOrPastTheDaysCalls(t *testing.T) {
	r := newRig(t, func(c *eveningset.Config) { c.MatchBudget = time.Millisecond })
	r.goals.set("sailing")
	r.matcher.before = func(context.Context) { time.Sleep(2 * time.Millisecond) }
	for i := range 2 * eveningset.MaxMatchCallsPerDay {
		r.save(fmt.Sprint("b", i), i%24)
	}
	// Two processes, as while a new version is deployed.
	other := eveningset.New(r.config)
	var wg sync.WaitGroup
	for i := range 60 {
		for _, s := range []*eveningset.Service{r.service, other} {
			wg.Go(func() {
				s.MatchMore(ctx, on(1))
				if i%10 == 0 {
					if _, err := s.Tonight(ctx, on(1)); err != nil {
						t.Error(err)
					}
				}
			})
		}
	}
	wg.Wait()
	r.service.Wait(ctx)
	other.Wait(ctx)
	r.match(on(1))
	asked := r.matcher.calls()
	if len(asked) != eveningset.MaxMatchCallsPerDay {
		t.Errorf("asked %d times", len(asked))
	}
	slices.Sort(asked)
	if once := slices.Compact(slices.Clone(asked)); len(once) != len(asked) {
		t.Errorf("asked twice: %v", asked)
	}
}

// The Bookmark's text and the model's words stay out of the log.
func TestMatchingLogsNothingThatWasSavedOrAnswered(t *testing.T) {
	var log strings.Builder
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	r := newRig(t)
	r.goals.set("private goal")
	r.save("private title", 1, func(b *karakeepfake.Bookmark) { b.Description = "private text" })
	r.matcher.err = errors.New("the model said: private words")
	r.poll(on(1))
	r.karakeep.SetDown(true)
	r.poll(on(2))
	if strings.Contains(log.String(), "private") || strings.Contains(log.String(), "127.0.0.1") || strings.Count(log.String(), "\n") != 2 {
		t.Errorf("log:\n%s", log.String())
	}
}
