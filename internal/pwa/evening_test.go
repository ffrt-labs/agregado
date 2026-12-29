package pwa

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/eveningset/eveningsettest"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/karakeep"
	"github.com/felipeafreitas/agregado/internal/karakeep/karakeepfake"
)

// inSource checks that the page's source has each of want, in that order.
func inSource(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		_, after, found := strings.Cut(body, w)
		if !found {
			t.Fatalf("no %q in:\n%s", w, body)
		}
		body = after
	}
}

type gardenGoal struct{}

func (gardenGoal) Goals(context.Context) (goals.List, error) {
	return goals.List{{ID: 1, Text: goals.Text{Title: "Plant a <garden>", Why: "Spring"}, Active: true}}, nil
}
func (gardenGoal) MatchGoal(_ context.Context, title, _ string, _ goals.List) (int64, error) {
	if strings.Contains(title, "Tomatoes") {
		return 1, nil
	}
	return 0, nil
}

// eveningFixture is the evening of December 29 at 20:00 in Berlin, with two
// Bookmarks saved: one with a copy that matches a Goal, one without.
func eveningFixture(t *testing.T) (*fixture, *karakeepfake.Server, *eveningsettest.Memory) {
	t.Helper()
	fake := karakeepfake.New(
		karakeepfake.Bookmark{ID: "bk_1", URL: "https://www.garden.example/tomatoes?a=1&b=2", Title: "Tomatoes & <peat>", Note: "For the <balcony>\n\ntodoist:9",
			HTML:      `<h1>Sowing</h1><p onclick="x()">Sow <em>early</em>.</p><script>alert(1)</script><img src="https://track.example/p.gif">` + strings.Repeat("<p>one two three four five six seven eight nine ten</p>", 60),
			CreatedAt: time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)},
		karakeepfake.Bookmark{ID: "bk_2", URL: "https://film.example/watch", Title: "A film", Note: "todoist:10", CreatedAt: time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)},
	)
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	store := &eveningsettest.Memory{}
	f := newFixture()
	f.now = time.Date(2026, 12, 29, 19, 0, 0, 0, time.UTC)
	f.evening = eveningset.New(eveningset.Config{Bookmarks: karakeep.New(server.URL, "key", 0), Store: store, Goals: gardenGoal{}, Matcher: gardenGoal{}})
	return f, fake, store
}

func TestTheEveningSetShowsOneItemAtATime(t *testing.T) {
	f, _, _ := eveningFixture(t)
	w := f.serve(get("/evening"))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	first, rest, _ := strings.Cut(body, "</article>")
	inSource(t, first, "1 of 2", "garden.example", "3 min", "Tomatoes &amp; &lt;peat&gt;", "For your Goal", "Plant a &lt;garden&gt;",
		"Why you saved it", "For the &lt;balcony&gt;", "<h2>Sowing</h2><p>Sow <em>early</em>.</p>",
		`action="/evening/2026-12-29/1/done"`, `action="/evening/2026-12-29/1/skip"`, `href="https://www.garden.example/tomatoes?a=1&amp;b=2"`)
	for _, no := range []string{"todoist", "onclick", "alert(1)</script>", "track.example"} {
		if strings.Contains(body, no) {
			t.Errorf("the page has %q", no)
		}
	}
	// The second is on the page, for reading offline, but not shown yet; nor
	// is the end.
	second, end, _ := strings.Cut(rest, "</article>")
	inSource(t, second, `data-item="2" hidden`, "2 of 2", "film.example", "A film", "no readable copy", `href="https://film.example/watch"`)
	if strings.Contains(second, " min<") || strings.Contains(second, "Why you saved it") || strings.Contains(second, "For your Goal") {
		t.Errorf("second item:\n%s", second)
	}
	inSource(t, end, `data-end hidden`, "That’s the evening")
}

func TestActingOnTheLastItemEndsTheEvening(t *testing.T) {
	f, fake, _ := eveningFixture(t)
	f.serve(get("/evening"))
	w := f.serve(post("/evening/2026-12-29/1/done", nil))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("done = %d to %q", w.Code, w.Header().Get("Location"))
	}
	if !fake.Archived("bk_1") {
		t.Error("Done did not archive the Bookmark")
	}
	body := f.serve(get("/evening")).Body.String()
	if strings.Contains(body, "Tomatoes") || !strings.Contains(body, `data-item="2">`) {
		t.Errorf("after the first is Done:\n%s", body)
	}
	// app.js sends an action itself and needs no page back.
	skip := post("/evening/2026-12-29/2/skip", nil)
	skip.Header.Set(ActionHeader, "1")
	if w := f.serve(skip); w.Code != http.StatusNoContent {
		t.Errorf("skip = %d", w.Code)
	}
	if fake.Archived("bk_2") {
		t.Error("Skip archived the Bookmark")
	}
	body = f.serve(get("/evening")).Body.String()
	if strings.Contains(body, "data-item") || !strings.Contains(body, "data-end>") {
		t.Errorf("after the last:\n%s", body)
	}
	for _, no := range []string{"Load more", "load more", "Bookmarks left", "waiting"} {
		if strings.Contains(body, no) {
			t.Errorf("the end says %q", no)
		}
	}
}

// Sent after the Rollover, an action still names its own evening.
func TestAnActionMadeOfflineCountsForItsOwnEvening(t *testing.T) {
	f, _, store := eveningFixture(t)
	f.serve(get("/evening"))
	f.now = f.now.Add(12 * time.Hour)
	for range 2 {
		if w := f.serve(post("/evening/2026-12-29/2/skip", nil)); w.Code != http.StatusSeeOther {
			t.Fatalf("replay = %d", w.Code)
		}
	}
	pasts, _ := store.Pasts(context.Background())
	if len(pasts["bk_2"].Skipped) != 1 {
		t.Errorf("past = %+v", pasts["bk_2"])
	}
}

func TestAnActionOnNothingIsNotFoundAndACrossSiteOneRefused(t *testing.T) {
	f, _, _ := eveningFixture(t)
	f.serve(get("/evening"))
	for _, path := range []string{"/evening/2026-12-29/3/done", "/evening/2026-12-29/0/done", "/evening/2026-12-29/x/done", "/evening/2026-12-28/1/done", "/evening/today/1/done", "/evening/2026-12-29/1/archive"} {
		if w := f.serve(post(path, nil)); w.Code != http.StatusNotFound {
			t.Errorf("%s = %d", path, w.Code)
		}
	}
	r := post("/evening/2026-12-29/1/done", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if w := f.serve(r); w.Code != http.StatusForbidden {
		t.Errorf("cross-site = %d", w.Code)
	}
}

func TestOnlyAReaderOpensTheEvening(t *testing.T) {
	f, _, store := eveningFixture(t)
	evening := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	prefetch := get("/evening")
	prefetch.Header.Set(PrefetchHeader, "1")
	f.serve(prefetch)
	if set, _, _ := store.Set(context.Background(), evening); set.OpenedAt != nil {
		t.Error("a pre-cache opened the evening")
	}
	f.serve(get("/evening"))
	if set, _, _ := store.Set(context.Background(), evening); set.OpenedAt == nil {
		t.Error("a visit did not open the evening")
	}
	f.serve(post("/evening/2026-12-29/1/open", nil))
	if set, _, _ := store.Set(context.Background(), evening); set.Items[0].OriginalOpenedAt == nil || set.Items[0].Acted() {
		t.Errorf("after opening the original = %+v", set.Items[0])
	}
	// Not an Open: it teaches the profile nothing.
	if len(f.opens.opened) != 0 {
		t.Errorf("Opens = %v", f.opens.opened)
	}
}

func TestTheEveningSetSaysWhyThereIsNone(t *testing.T) {
	f, _, _ := eveningFixture(t)
	f.now = time.Date(2026, 12, 29, 15, 59, 0, 0, time.UTC)
	early := f.serve(get("/evening")).Body.String()

	empty, fake, _ := eveningFixture(t)
	fake.Remove("bk_1")
	fake.Remove("bk_2")

	unset := newFixture()
	for name, c := range map[string]struct{ body, want string }{
		"too early":  {early, "opens at 17:00"},
		"empty":      {empty.serve(get("/evening")).Body.String(), "Nothing is waiting"},
		"not set up": {unset.serve(get("/evening")).Body.String(), "not set up"},
	} {
		if !strings.Contains(c.body, c.want) || strings.Contains(c.body, "data-end") || strings.Contains(c.body, "data-item") {
			t.Errorf("%s: no %q in\n%s", name, c.want, c.body)
		}
	}
}

func TestWithKarakeepDownThePageSaysSoAndNamesNoHost(t *testing.T) {
	log := evidencetest.Capture(t)
	f, fake, store := eveningFixture(t)
	fake.SetDown(true)
	w := f.serve(get("/evening"))
	// 503, so that the service worker does not keep it.
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "Karakeep is not answering") {
		t.Fatalf("down = %d\n%s", w.Code, w.Body)
	}
	if r := log.OneError(); r.Code != "pwa.load_failed" || r.Cause != "dependency" || r.Func != "App.showEvening" {
		t.Errorf("record = %+v", r)
	}
	if strings.Contains(log.String()+w.Body.String(), "127.0.0.1") {
		t.Errorf("the host is named:\n%s", log)
	}
	if _, found, _ := store.Set(context.Background(), time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)); found {
		t.Error("a set was stored")
	}

	fake.SetDown(false)
	if w := f.serve(get("/evening")); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Tomatoes") {
		t.Fatalf("back = %d", w.Code)
	}
	// Down once the set is built: its items are still there, to read at the
	// original, and can be acted on.
	fake.SetDown(true)
	w = f.serve(get("/evening"))
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("without the copies = %d", w.Code)
	}
	inSource(t, w.Body.String(), "3 min", "Tomatoes", "Karakeep is not answering", `href="https://www.garden.example/tomatoes?a=1&amp;b=2"`)
	if w := f.serve(post("/evening/2026-12-29/1/done", nil)); w.Code != http.StatusSeeOther {
		t.Errorf("Done with Karakeep down = %d", w.Code)
	}
}

type brokenEvening struct{ Evening }

func (brokenEvening) Tonight(context.Context, time.Time) (eveningset.Tonight, error) {
	return eveningset.Tonight{}, errors.New("no table")
}
func (brokenEvening) Takeaway(context.Context, eveningset.ItemID, string, time.Time) error {
	return errors.New("no table")
}
func (brokenEvening) Act(context.Context, eveningset.ItemID, eveningset.Action, time.Time) error {
	return errors.New("no table")
}

func TestOurOwnFailureIsAnErrorPage(t *testing.T) {
	for _, c := range []struct {
		request        *http.Request
		code, function string
	}{
		{get("/evening"), "pwa.load_failed", "App.showEvening"},
		// 500, so that app.js keeps the action and sends it again.
		{post("/evening/2026-12-29/1/done", nil), "pwa.save_failed", "App.actOnEvening"},
	} {
		log := evidencetest.Capture(t)
		f := newFixture()
		f.evening = brokenEvening{}
		if w := f.serve(c.request); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "no table") {
			t.Errorf("%s = %d %s", c.function, w.Code, w.Body)
		}
		if r := log.OneError(); r.Code != c.code || r.Func != c.function {
			t.Errorf("record = %+v", r)
		}
	}
}

func TestTheEveningSetIsOneTapAwayWithOrWithoutAnEdition(t *testing.T) {
	f := newFixture()
	bar, _, _ := strings.Cut(f.serve(get("/")).Body.String(), "</header>")
	if !strings.Contains(bar, `<a href="/evening">Evening</a>`) {
		t.Errorf("no link in the bar without an Edition:\n%s", bar)
	}
	f.editions.artifact, f.editions.found = edition(), true
	inSource(t, f.serve(get("/")).Body.String(), comingUpTab, `<a href="/evening">Evening Set</a>`)
}

// It works without script too, but offline it is this that keeps an action.
func TestTheWorkerKeepsTheEveningAndSendsWhatWasDoneOffline(t *testing.T) {
	f := newFixture()
	worker := f.serve(get("/sw.js")).Body.String()
	for _, want := range []string{`url.pathname === "/evening"`, `importScripts("/static/outbox.js")`, `"/static/outbox.js"`, `addEventListener("sync"`} {
		if !strings.Contains(worker, want) {
			t.Errorf("sw.js lacks %s", want)
		}
	}
	outbox := f.serve(get("/static/outbox.js"))
	if outbox.Code != http.StatusOK || !strings.Contains(outbox.Body.String(), fmt.Sprintf("%q", ActionHeader)) {
		t.Errorf("outbox.js = %d, or lacks %s", outbox.Code, ActionHeader)
	}
	inSource(t, f.serve(get("/evening")).Body.String(), `src="/static/outbox.js"`, `src="/static/app.js"`)
}

// foundDiscoveries are one of each kind, as eveningset.Finder gives them.
type foundDiscoveries struct{}

func (foundDiscoveries) Discover(context.Context, eveningset.Wanted) ([]eveningset.Item, error) {
	return []eveningset.Item{
		{Ref: "art-1", Title: "Winter <sowing>", URL: "https://www.soil.example/winter", Source: "Allotment & Co", GoalID: 1, Goal: "Plant a <garden>"},
		{Ref: "art-2", Title: "Owls in the city", URL: "https://birds.example/owls", Source: "Morning Brief"},
	}, nil
}

func TestADiscoverySaysWhichKindItIsAndWhereItCameFrom(t *testing.T) {
	f, fake, store := eveningFixture(t)
	f.evening.(*eveningset.Service).Discoveries = foundDiscoveries{}
	body := f.serve(get("/evening")).Body.String()
	items := strings.Split(body, "</article>")
	if len(items) != 5 {
		t.Fatalf("%d items:\n%s", len(items)-1, body)
	}
	inSource(t, items[2], "3 of 4", "soil.example", "Winter &lt;sowing&gt;", "Discovery from", "Allotment &amp; Co", "It fits your Goal:", "Plant a &lt;garden&gt;",
		"You did not save this one", `href="https://www.soil.example/winter"`, "data-original")
	inSource(t, items[3], "4 of 4", "birds.example", "Owls in the city", "Discovery from", "Morning Brief", "A surprise, outside your usual topics",
		`href="https://birds.example/owls"`)
	for name, no := range map[string]string{items[0]: "Discovery", items[1]: "Discovery", items[2]: "surprise", items[3]: "Goal"} {
		if strings.Contains(name, no) {
			t.Errorf("%q in:\n%s", no, name)
		}
	}
	for _, item := range items[2:4] {
		for _, no := range []string{"no readable copy", "Why you saved it", "For your Goal", "/articles/"} {
			if strings.Contains(item, no) {
				t.Errorf("a Discovery has %q:\n%s", no, item)
			}
		}
	}

	// Which one was opened is kept, and Done asks nothing of Karakeep.
	for _, action := range []string{"4/open", "4/done"} {
		if w := f.serve(post("/evening/2026-12-29/"+action, nil)); w.Code != http.StatusSeeOther {
			t.Errorf("%s = %d", action, w.Code)
		}
	}
	want := eveningset.DiscoveryTrial{Fitting: eveningset.Tally{Shown: 1}, Surprise: eveningset.Tally{Shown: 1, Opened: 1}}
	if trial, err := store.DiscoveryTrial(context.Background()); err != nil || trial != want {
		t.Errorf("trial = %+v, %v", trial, err)
	}
	if fake.Archived("art-2") || len(f.opens.opened) != 0 {
		t.Error("a Discovery was archived, or its opening counted as an Open")
	}
}

func TestACopyThatCannotBeReadIsNotTheEndOfTheSet(t *testing.T) {
	f, fake, _ := eveningFixture(t)
	fake.Change("bk_2", func(b *karakeepfake.Bookmark) { b.HTML = "<p>Text</p>" })
	f.serve(get("/evening"))
	fake.SetBroken("bk_2")
	w := f.serve(get("/evening"))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "Karakeep is not answering") {
		t.Errorf("one copy that cannot be read = %d\n%s", w.Code, w.Body)
	}
	inSource(t, w.Body.String(), "<h2>Sowing</h2>", "Its copy could not be read just now. You can read it at the original.", `href="https://film.example/watch"`)
}

func TestADiscoveryShowsWhatItsArticleSays(t *testing.T) {
	f, _, _ := eveningFixture(t)
	f.evening.(*eveningset.Service).Discoveries = foundDiscoveries{}
	f.articles["art-1"] = Article{ID: "art-1", Summary: `{"kind":"guide","claims":["The article is truncated.","Sow <garlic> in November.","Cover the bed.","A third."]}`}
	f.articles["art-2"] = Article{ID: "art-2", Summary: "[content: partial]\n"}
	items := strings.Split(f.serve(get("/evening")).Body.String(), "</article>")
	inSource(t, items[2], "Winter &lt;sowing&gt;", `<p class="claim">Sow &lt;garlic&gt; in November.</p>`, `<p class="claim">Cover the bed.</p>`, "You did not save this one")
	for _, no := range []string{"truncated", "A third"} {
		if strings.Contains(items[2], no) {
			t.Errorf("it says %q", no)
		}
	}
	if n := strings.Count(items[3], `class="claim"`); n != 1 {
		t.Errorf("with no usable claim there are %d paragraphs:\n%s", n, items[3])
	}
	if len(f.opens.opened) != 0 {
		t.Error("showing it was an Open")
	}
	// Its Article may be gone, or its table out of reach: the set still shows.
	delete(f.articles, "art-1")
	if w := f.serve(get("/evening")); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Winter &lt;sowing&gt;") {
		t.Errorf("without its Article = %d", w.Code)
	}
}

// A Discovery has no copy to miss: with Karakeep down it reads as ever.
func TestADiscoveryDoesNotNeedKarakeep(t *testing.T) {
	f, fake, _ := eveningFixture(t)
	f.evening.(*eveningset.Service).Discoveries = foundDiscoveries{}
	f.serve(get("/evening"))
	fake.SetDown(true)
	items := strings.Split(f.serve(get("/evening")).Body.String(), "</article>")
	if len(items) != 5 || strings.Contains(items[2], "Karakeep") {
		t.Errorf("with Karakeep down:\n%s", strings.Join(items, "</article>"))
	}
}
