package eveningset_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/eveningset/eveningsettest"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/karakeep"
	"github.com/felipeafreitas/agregado/internal/karakeep/karakeepfake"
)

var ctx = context.Background()

// berlin is a time of December 2026 on Berlin's clocks.
func berlin(day, hour int) time.Time {
	return time.Date(2026, 12, day, hour-1, 0, 0, 0, time.UTC)
}

type goalList struct{ goals.List }

func (g *goalList) Goals(context.Context) (goals.List, error) { return g.List, nil }

func (g *goalList) set(titles ...string) {
	g.List = nil
	for i, title := range titles {
		g.List = append(g.List, goals.Goal{ID: int64(i + 1), Text: goals.Text{Title: title, Why: "because"}, Active: true})
	}
}

// matcher says a Bookmark fits the Goal whose title is a word of its own.
type matcher struct {
	mu     sync.Mutex
	asked  []string
	reads  []string
	err    error
	before func(context.Context)
}

func (m *matcher) MatchGoal(ctx context.Context, title, extract string, active goals.List) (int64, error) {
	if m.before != nil {
		m.before(ctx)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked, m.reads = append(m.asked, title), append(m.reads, extract)
	if err := cmp.Or(m.err, ctx.Err()); err != nil {
		return 0, err
	}
	for _, g := range active {
		if slices.Contains(strings.Fields(title), g.Title) {
			return g.ID, nil
		}
	}
	return 0, nil
}

type rig struct {
	t        *testing.T
	karakeep *karakeepfake.Server
	store    *eveningsettest.Memory
	goals    *goalList
	matcher  *matcher
	config   eveningset.Config
	service  *eveningset.Service
}

func newRig(t *testing.T, change ...func(*eveningset.Config)) *rig {
	t.Helper()
	r := &rig{t: t, karakeep: karakeepfake.New(), store: &eveningsettest.Memory{}, goals: &goalList{}, matcher: &matcher{}}
	server := httptest.NewServer(r.karakeep)
	t.Cleanup(server.Close)
	r.config = eveningset.Config{Bookmarks: karakeep.New(server.URL, "key", 0), Store: r.store, Goals: r.goals, Matcher: r.matcher}
	for _, c := range change {
		c(&r.config)
	}
	r.service = eveningset.New(r.config)
	return r
}

// save puts a Bookmark in Karakeep, saved at that hour of December 1.
func (r *rig) save(id string, hour int, change ...func(*karakeepfake.Bookmark)) {
	b := karakeepfake.Bookmark{ID: id, URL: "https://example.com/" + id, Title: id, Description: "About " + id,
		HTML: "<p>The copy of " + id + "</p>", CreatedAt: time.Date(2026, 12, 1, hour, 0, 0, 0, time.UTC)}
	for _, c := range change {
		c(&b)
	}
	r.karakeep.Add(b)
}

func (r *rig) tonight(now time.Time) eveningset.Tonight {
	r.t.Helper()
	tonight, err := r.service.Tonight(ctx, now)
	if err != nil {
		r.t.Fatalf("Tonight: %v", err)
	}
	return tonight
}

func (r *rig) refs(now time.Time) []string {
	r.t.Helper()
	return refs(r.tonight(now).Set.Items)
}

func refs(items []eveningset.Item) []string {
	out := []string{}
	for _, i := range items {
		out = append(out, i.Ref)
	}
	return out
}

func (r *rig) want(now time.Time, want ...string) {
	r.t.Helper()
	if got := r.refs(now); !slices.Equal(got, want) {
		r.t.Errorf("tonight's set = %v, want %v", got, want)
	}
}

func TestASetIsTheNewestFiveWithThoseMatchingAGoalFirst(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing", "chess")
	for i, title := range []string{"old sailing", "one", "two", "three", "chess", "four", "five"} {
		r.save(title, i+1)
	}
	tonight := r.tonight(berlin(2, 20))
	if tonight.Status != eveningset.Ready {
		t.Fatalf("status = %v", tonight.Status)
	}
	items := tonight.Set.Items
	if got := refs(items); !slices.Equal(got, []string{"chess", "old sailing", "five", "four", "three"}) {
		t.Errorf("set = %v", got)
	}
	if items[0].Goal != "chess" || items[0].GoalID != 2 || items[1].Goal != "sailing" || items[2].Goal != "" || items[2].GoalID != 0 {
		t.Errorf("Goals = %+v", items)
	}
	for i, item := range items {
		if item.Position != i+1 || item.Kind != eveningset.Bookmark || item.Minutes != 1 || item.Acted() {
			t.Errorf("item %d = %+v", i, item)
		}
	}
}

func TestAShortEveningIsShortAndAnEmptyOneIsNotStored(t *testing.T) {
	r := newRig(t)
	if got := r.tonight(berlin(2, 20)); got.Status != eveningset.Empty || len(got.Set.Items) != 0 {
		t.Fatalf("with nothing saved = %+v", got)
	}
	// Something saved later the same evening is still offered.
	r.save("a", 1)
	r.save("b", 2)
	r.want(berlin(2, 21), "b", "a")
}

func TestASetIsFrozenForItsEvening(t *testing.T) {
	r := newRig(t)
	r.save("a", 1)
	r.want(berlin(2, 20), "a")
	r.save("b", 2)
	r.goals.set("a")
	r.want(berlin(2, 23), "a")
	r.want(berlin(3, 3), "a") // still that evening
	if got := r.tonight(berlin(3, 5)); got.Status != eveningset.TooEarly || len(got.Set.Items) != 0 {
		t.Errorf("the next morning = %+v", got)
	}
	r.want(berlin(3, 17), "a", "b")
}

func TestASetIsBuiltFromFiveInTheAfternoon(t *testing.T) {
	r := newRig(t)
	r.save("a", 1)
	got := r.tonight(berlin(2, 17).Add(-time.Minute))
	if got.Status != eveningset.TooEarly || !got.Opens.Equal(berlin(2, 17)) || !got.Evening.Equal(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("at 16:59 = %+v", got)
	}
	r.save("b", 2) // saved during the day, so not missed
	r.want(berlin(2, 17), "b", "a")
}

func TestASetOpensEarlierWhenTheNotificationIsEarlier(t *testing.T) {
	asked := eveningset.TimeOfDay{Hour: 15}
	r := newRig(t, func(c *eveningset.Config) {
		c.Opens = func(context.Context) (eveningset.TimeOfDay, error) { return asked, nil }
	})
	r.save("a", 1)
	if got := r.tonight(berlin(2, 14)); got.Status != eveningset.TooEarly || !got.Opens.Equal(berlin(2, 15)) {
		t.Fatalf("at 14:00 = %+v", got)
	}
	r.want(berlin(2, 15), "a")
	// Moving it later does not hide a set that exists.
	asked = eveningset.TimeOfDay{Hour: 21}
	r.want(berlin(2, 16), "a")
}

func TestWithKarakeepDownNothingIsStoredAndALaterOpeningTriesAgain(t *testing.T) {
	r := newRig(t)
	r.save("a", 1)
	r.karakeep.SetDown(true)
	_, err := r.service.Tonight(ctx, berlin(2, 18))
	if !errors.Is(err, eveningset.ErrUnavailable) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("Karakeep down = %v", err)
	}
	r.karakeep.SetDown(false)
	r.want(berlin(2, 19), "a")
	// Not even the launch was recorded while it was down.
	if at, _ := r.store.Launch(ctx, berlin(9, 9)); !at.Equal(berlin(2, 19)) {
		t.Errorf("launched at %v", at)
	}
}

func TestLaunchIsTheFirstTryThatReachedKarakeepEvenWithNothingToOffer(t *testing.T) {
	r := newRig(t)
	r.tonight(berlin(2, 9))  // too early: no try
	r.tonight(berlin(2, 20)) // nothing to offer
	r.save("a", 1)
	r.tonight(berlin(3, 20))
	if at, _ := r.store.Launch(ctx, berlin(9, 9)); !at.Equal(berlin(2, 20)) {
		t.Errorf("launched at %v, want the first evening", at)
	}
}

func TestWithoutKarakeepSettingsItIsNotSetUp(t *testing.T) {
	for name, bookmarks := range map[string]eveningset.Library{"none": nil, "a client without settings": karakeep.New("", "", 0)} {
		r := newRig(t, func(c *eveningset.Config) { c.Bookmarks = bookmarks })
		if got := r.tonight(berlin(2, 20)); got.Status != eveningset.NotSetUp {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestAnItemSaysWhatItIsAndWhyItWasSaved(t *testing.T) {
	r := newRig(t)
	r.save("a", 1, func(b *karakeepfake.Bookmark) {
		b.Note = "For the garden\nsee chapter 2\n\nFrom my list\n\ntodoist:123\ntodoist-subtasks:4,5\n\nAgain, for spring\n\ntodoist:456"
		b.HTML = "<p>" + strings.Repeat("word ", 700) + "</p>"
	})
	r.save("no-title", 2, func(b *karakeepfake.Bookmark) {
		b.Title, b.URL, b.HTML = "", "https://www.example.com/long/path", ""
	})
	items := r.tonight(berlin(2, 20)).Set.Items
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if a := items[1]; a.Why != "For the garden\nsee chapter 2\n\nFrom my list\n\nAgain, for spring" || a.Minutes != 4 {
		t.Errorf("a = %+v", a)
	}
	if n := items[0]; n.Title != "example.com" || n.Host() != "example.com" || n.Why != "" || n.Minutes != 0 {
		t.Errorf("without a title or a copy = %+v", n)
	}
}

// Such a Bookmark has nothing to read and nowhere to go.
func TestABookmarkWithNoCopyAndNoSafeLinkIsLeftOut(t *testing.T) {
	r := newRig(t)
	r.save("script", 9, func(b *karakeepfake.Bookmark) { b.URL, b.HTML = "javascript:alert(1)", "" })
	r.save("blank", 8, func(b *karakeepfake.Bookmark) { b.URL, b.HTML = "", "" })
	r.save("copy-only", 7, func(b *karakeepfake.Bookmark) { b.URL = "javascript:alert(1)" })
	items := r.tonight(berlin(2, 20)).Set.Items
	if len(items) != 1 || items[0].Ref != "copy-only" || items[0].URL != "" {
		t.Errorf("items = %+v", items)
	}
}

func TestMatchingIsAskedOnceUntilTheGoalsChange(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing")
	r.save("a", 1)
	r.save("sailing", 2)
	r.want(berlin(2, 20), "sailing", "a")
	r.save("b", 3)
	r.want(berlin(3, 20), "sailing", "b", "a")
	slices.Sort(r.matcher.asked)
	if !slices.Equal(r.matcher.asked, []string{"a", "b", "sailing"}) {
		t.Errorf("asked about %v, want each once", r.matcher.asked)
	}
	r.goals.set("a")
	r.want(berlin(4, 20), "a", "b", "sailing")
	if len(r.matcher.asked) != 6 {
		t.Errorf("asked %d times after the Goals changed, want 6", len(r.matcher.asked))
	}
	r.goals.set("sailing") // back to what was asked before
	r.want(berlin(5, 20), "sailing", "b", "a")
	if len(r.matcher.asked) != 6 {
		t.Errorf("asked %d times, want no more", len(r.matcher.asked))
	}
}

func TestWithoutActiveGoalsNothingIsAsked(t *testing.T) {
	r := newRig(t)
	r.goals.List = goals.List{{ID: 1, Text: goals.Text{Title: "a", Why: "b"}}} // Parked
	r.save("a", 1)
	r.want(berlin(2, 20), "a")
	if len(r.matcher.asked) != 0 {
		t.Errorf("asked about %v", r.matcher.asked)
	}
}

func TestMatchingReadsTheDescriptionOrElseTheCopy(t *testing.T) {
	r := newRig(t)
	r.goals.set("x")
	r.save("described", 2)
	r.save("bare", 1, func(b *karakeepfake.Bookmark) {
		b.Description, b.HTML = "", "<h1>Ropes</h1><script>no()</script><p>"+strings.Repeat("knots ", 500)+"</p>"
	})
	r.tonight(berlin(2, 20))
	got := map[string]string{}
	for i, title := range r.matcher.asked {
		got[title] = r.matcher.reads[i]
	}
	if got["described"] != "About described" {
		t.Errorf("described = %q", got["described"])
	}
	if e := got["bare"]; !strings.HasPrefix(e, "Ropes knots") || len(e) > eveningset.MaxExtract {
		t.Errorf("bare = %d bytes: %.40q", len(e), e)
	}
}

func TestMatchingKeepsToItsShareOfTheDaysAllowance(t *testing.T) {
	r := newRig(t)
	r.goals.set("last")
	for i := range eveningset.MaxMatchCallsPerDay + 10 {
		r.save(fmt.Sprint("b", i), i+2)
	}
	r.save("last", 1) // the oldest, so asked about last
	if got := r.refs(berlin(20, 20)); len(got) != 5 || slices.Contains(got, "last") {
		t.Errorf("the first evening = %v", got)
	}
	if len(r.matcher.asked) != eveningset.MaxMatchCallsPerDay {
		t.Errorf("asked %d times, want %d", len(r.matcher.asked), eveningset.MaxMatchCallsPerDay)
	}
	// The next day it goes on where it stopped.
	if got := r.refs(berlin(21, 20)); got[0] != "last" {
		t.Errorf("the second evening = %v", got)
	}
}

func TestAModelThatFailsLeavesBookmarksUnmatchedUntilAnotherDay(t *testing.T) {
	r := newRig(t)
	r.goals.set("sailing")
	for i := range 20 {
		r.save(fmt.Sprint("b", i), i+2)
	}
	r.save("sailing", 1)
	r.matcher.err = errors.New("out of quota")
	r.want(berlin(2, 20), "b19", "b18", "b17", "b16", "b15")
	if n := len(r.matcher.asked); n > 8 {
		t.Errorf("a failing model was asked %d times", n)
	}
	r.matcher.err = nil
	if got := r.refs(berlin(3, 20)); got[0] != "sailing" {
		t.Errorf("the next evening = %v", got)
	}
}

func TestASlowModelDoesNotHoldUpTheSet(t *testing.T) {
	r := newRig(t, func(c *eveningset.Config) { c.MatchBudget = 30 * time.Millisecond })
	r.goals.set("a")
	r.matcher.before = func(ctx context.Context) { <-ctx.Done() }
	r.save("a", 1)
	r.save("b", 2)
	start := time.Now()
	r.want(berlin(2, 20), "b", "a")
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the set took %v", took)
	}
	if matches, _ := r.store.Matches(ctx, r.goals.Version()); len(matches) != 0 {
		t.Errorf("a call that was cut off was stored: %v", matches)
	}
}

func TestTwoOpeningsAtOnceBuildOneSet(t *testing.T) {
	r := newRig(t)
	r.goals.set("x")
	for i := range 6 {
		r.save(fmt.Sprint("b", i), i+1)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { r.tonight(berlin(2, 20)) })
	}
	wg.Wait()
	if len(r.matcher.asked) != 6 {
		t.Errorf("asked %d times, want 6", len(r.matcher.asked))
	}
}

func TestAReaderWhoLeavesDoesNotStopTheBuild(t *testing.T) {
	r := newRig(t)
	r.goals.set("a")
	left, leave := context.WithCancel(ctx)
	r.matcher.before = func(context.Context) { leave() }
	r.save("a", 1)
	if _, err := r.service.Tonight(left, berlin(2, 20)); err != nil {
		t.Fatal(err)
	}
	if set, found, _ := r.store.Set(ctx, eveningset.Evening(berlin(2, 20))); !found || set.Items[0].Goal != "a" {
		t.Errorf("stored = %+v, %v", set, found)
	}
}

func TestDoneArchivesTheBookmarkAndSkipLeavesIt(t *testing.T) {
	r := newRig(t)
	r.save("a", 1)
	r.save("b", 2)
	evening := r.tonight(berlin(2, 20)).Evening
	act := func(position int, action eveningset.Action) {
		t.Helper()
		if err := r.service.Act(ctx, evening, position, action, berlin(2, 21)); err != nil {
			t.Fatal(err)
		}
	}
	act(1, eveningset.Done)
	act(1, eveningset.Done)
	act(2, eveningset.Skip)
	act(2, eveningset.OpenOriginal)
	if !r.karakeep.Archived("b") || r.karakeep.Archived("a") {
		t.Errorf("archived: a %v, b %v", r.karakeep.Archived("a"), r.karakeep.Archived("b"))
	}
	got := r.tonight(berlin(2, 22))
	if got.Status != eveningset.Ready || len(got.Set.Waiting()) != 0 {
		t.Errorf("after the last = %+v", got)
	}
	if before, after := (eveningset.Set{Items: []eveningset.Item{{Minutes: 3}, {Minutes: 4}, {}}}).MinutesWaiting(), got.Set.MinutesWaiting(); before != 7 || after != 0 {
		t.Errorf("minutes waiting = %d, and %d after the last", before, after)
	}
	r.want(berlin(3, 20), "a") // a Skipped one comes back another evening
	if err := r.service.Act(ctx, evening, 3, eveningset.Done, berlin(2, 21)); !errors.Is(err, eveningset.ErrNoItem) {
		t.Errorf("no such item = %v", err)
	}
}

func TestDoneWithKarakeepDownIsKeptAndArchivedLater(t *testing.T) {
	r := newRig(t)
	r.save("a", 1)
	r.save("gone", 2)
	evening := r.tonight(berlin(2, 20)).Evening
	r.karakeep.SetDown(true)
	for position := 1; position <= 2; position++ {
		if err := r.service.Act(ctx, evening, position, eveningset.Done, berlin(2, 21)); err != nil {
			t.Fatalf("Done with Karakeep down = %v", err)
		}
	}
	if got := r.tonight(berlin(2, 22)); len(got.Set.Waiting()) != 0 {
		t.Errorf("still waiting: %+v", got.Set.Waiting())
	}
	r.karakeep.SetDown(false)
	r.karakeep.Remove("gone")
	if got := r.tonight(berlin(3, 20)); got.Status != eveningset.Empty {
		t.Errorf("the next evening offers %+v", got.Set.Items)
	}
	if !r.karakeep.Archived("a") {
		t.Error("not archived the next evening")
	}
	if ids, _ := r.store.ToArchive(ctx); len(ids) != 0 {
		t.Errorf("still to archive: %v", ids)
	}
}

// A Done made offline, sent after the next evening's set was built.
func TestALateDoneCountsForItsOwnEveningAndTonight(t *testing.T) {
	r := newRig(t)
	r.save("a", 1)
	first := r.tonight(berlin(2, 20)).Evening
	r.want(berlin(3, 20), "a")
	if err := r.service.Act(ctx, first, 1, eveningset.Done, berlin(3, 21)); err != nil {
		t.Fatal(err)
	}
	if waiting := r.tonight(berlin(3, 21)).Set.Waiting(); len(waiting) != 0 {
		t.Errorf("tonight still offers %+v", waiting)
	}
}

func TestCopiesAreReadForWhatStillWaits(t *testing.T) {
	r := newRig(t)
	r.save("none", 1, func(b *karakeepfake.Bookmark) { b.HTML = "" })
	r.save("evil", 2, func(b *karakeepfake.Bookmark) { b.HTML = `<p onclick=x()>Text</p><script>x()</script>` })
	r.save("done", 3)
	r.save("gone", 4)
	tonight := r.tonight(berlin(2, 20))
	if err := r.service.Act(ctx, tonight.Evening, 2, eveningset.Done, berlin(2, 21)); err != nil {
		t.Fatal(err)
	}
	r.karakeep.Remove("gone")
	copies, err := r.service.Copies(ctx, r.tonight(berlin(2, 21)).Set)
	if err != nil || len(copies) != 1 || copies[3].HTML != "<p>Text</p>" {
		t.Errorf("Copies = %+v, %v", copies, err)
	}
	r.karakeep.SetDown(true)
	if copies, err := r.service.Copies(ctx, tonight.Set); !errors.Is(err, eveningset.ErrUnavailable) || len(copies) != 0 {
		t.Errorf("Copies with Karakeep down = %+v, %v", copies, err)
	}
}

func TestShowingASetIsRecordedOnceAndAskingIsNot(t *testing.T) {
	r := newRig(t)
	r.save("a", 1)
	set := r.tonight(berlin(2, 20)).Set
	if set.OpenedAt != nil {
		t.Error("asking what is waiting counted as opening it")
	}
	for _, h := range []int{21, 22} {
		if err := r.service.Shown(ctx, set, berlin(2, h)); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.tonight(berlin(2, 23)).Set.OpenedAt; got == nil || !got.Equal(berlin(2, 21)) {
		t.Errorf("opened at %v", got)
	}
}

// The seam of #312: it sees every Bookmark with its history, and decides.
func TestEligibilityDecidesWhichBookmarksAreOffered(t *testing.T) {
	var offered eveningset.Offer
	r := newRig(t, func(c *eveningset.Config) {
		c.Eligible = func(_ context.Context, o eveningset.Offer) ([]eveningset.Candidate, error) {
			offered = o
			return slices.DeleteFunc(slices.Clone(o.Candidates), func(c eveningset.Candidate) bool { return c.Skips > 0 }), nil
		}
	})
	r.goals.set("b")
	r.save("a", 1)
	r.save("b", 2)
	evening := r.tonight(berlin(2, 20)).Evening
	if err := r.service.Act(ctx, evening, 2, eveningset.Skip, berlin(2, 21)); err != nil {
		t.Fatal(err)
	}
	r.want(berlin(3, 20), "b")
	if !offered.Launch.Equal(berlin(2, 20)) || !offered.Now.Equal(berlin(3, 20)) || len(offered.Goals) != 1 || len(offered.Candidates) != 2 {
		t.Errorf("offer = %+v", offered)
	}
	if b, a := offered.Candidates[0], offered.Candidates[1]; b.Goal == nil || b.Goal.Title != "b" || b.Skips != 0 || a.Goal != nil || a.Skips != 1 || a.Bookmark.CreatedAt.IsZero() {
		t.Errorf("candidates = %+v", offered.Candidates)
	}
}

type discoveries struct {
	wanted eveningset.Wanted
	found  []eveningset.Item
	err    error
}

func (d *discoveries) Discover(_ context.Context, w eveningset.Wanted) ([]eveningset.Item, error) {
	d.wanted = w
	return d.found, d.err
}

// The seam of #315: Discoveries take free places only, two at most.
func TestDiscoveriesFillFreePlacesAfterTheBookmarks(t *testing.T) {
	found := []eveningset.Item{
		{Ref: "x", Title: "X", URL: "https://example.org/x", GoalID: 1, Goal: "G"},
		{Ref: "y", Title: "Y", URL: "https://example.org/y"}, {Ref: "z", Title: "Z", URL: "https://example.org/z"},
	}
	for saved, want := range map[int]int{0: 2, 2: 2, 4: 1, 5: 0, 7: 0} {
		d := &discoveries{found: found}
		r := newRig(t, func(c *eveningset.Config) { c.Discoveries = d })
		for i := range saved {
			r.save(fmt.Sprint("b", i), i+1)
		}
		items := r.tonight(berlin(2, 20)).Set.Items
		bookmarks := min(saved, eveningset.MaxItems)
		if len(items) != bookmarks+want || d.wanted.Free != want {
			t.Errorf("%d saved: %d items, asked for %d; want %d Discoveries", saved, len(items), d.wanted.Free, want)
			continue
		}
		for i, item := range items[bookmarks:] {
			if item.Kind != eveningset.Discovery || item.Position != bookmarks+i+1 || item.Ref != found[i].Ref || item.Goal != found[i].Goal {
				t.Errorf("%d saved: Discovery = %+v", saved, item)
			}
		}
		if want > 0 && len(d.wanted.Bookmarks) != bookmarks {
			t.Errorf("%d saved: it was told of %d Bookmarks", saved, len(d.wanted.Bookmarks))
		}
	}

	r := newRig(t, func(c *eveningset.Config) { c.Discoveries = &discoveries{err: errors.New("no index")} })
	r.save("a", 1)
	r.want(berlin(2, 20), "a") // a set without them is better than none
}
