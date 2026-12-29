package pwa

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/goals"
)

// fakeGoals keeps Goals as storage.GoalRepo does; its integration tests are
// the source of this behaviour.
type fakeGoals struct {
	list goals.List
	next int64
}

func (f *fakeGoals) Goals(context.Context) (goals.List, error) { return f.list, nil }

func (f *fakeGoals) find(id int64) *goals.Goal {
	for i := range f.list {
		if f.list[i].ID == id {
			return &f.list[i]
		}
	}
	return nil
}

func (f *fakeGoals) Add(_ context.Context, text goals.Text, active bool) (goals.Goal, error) {
	f.next++
	g := goals.Goal{ID: f.next, Text: text, Active: active && len(f.list.Active()) < goals.MaxActive}
	f.list = append(f.list, g)
	return g, nil
}

func (f *fakeGoals) Activate(_ context.Context, id, park int64) error {
	g := f.find(id)
	if g == nil {
		return goals.ErrNotFound
	}
	if g.Active {
		return nil
	}
	parked := f.find(park)
	if len(f.list.Active()) == goals.MaxActive && (parked == nil || !parked.Active) {
		return goals.ErrFull
	}
	if parked != nil {
		parked.Active = false
	}
	g.Active = true
	return nil
}

func (f *fakeGoals) change(id int64, fn func(*goals.Goal)) error {
	g := f.find(id)
	if g == nil {
		return goals.ErrNotFound
	}
	fn(g)
	return nil
}

func (f *fakeGoals) Park(_ context.Context, id int64) error {
	return f.change(id, func(g *goals.Goal) { g.Active = false })
}

func (f *fakeGoals) Reword(_ context.Context, id int64, text goals.Text) error {
	return f.change(id, func(g *goals.Goal) { g.Text = text })
}

func (f *fakeGoals) Remove(_ context.Context, id int64) error {
	for i := range f.list {
		if f.list[i].ID == id {
			f.list = append(f.list[:i], f.list[i+1:]...)
			return nil
		}
	}
	return goals.ErrNotFound
}

// withGoals is a fixture with a Goal per title, the first three active.
func withGoals(titles ...string) *fixture {
	f := newFixture()
	for _, title := range titles {
		f.goals.Add(context.Background(), goals.Text{Title: title, Why: "Because " + title}, true)
	}
	return f
}

// goalItem is one Goal's part of the Goals tab.
func goalItem(t *testing.T, body string, id int64) string {
	t.Helper()
	m := regexp.MustCompile(fmt.Sprintf(`(?s)<li id="goal-%d">.*?</li>`, id)).FindString(body)
	if m == "" {
		t.Fatalf("no Goal %d in:\n%s", id, body)
	}
	return m
}

// submit posts the form and follows its redirect to the page it ends on.
func submit(t *testing.T, f *fixture, path string, form url.Values) (location, body string) {
	t.Helper()
	w := f.serve(post(path, form))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("POST %s = %d %s", path, w.Code, w.Body)
	}
	location = w.Header().Get("Location")
	page, _, _ := strings.Cut(location, "#")
	got := f.serve(get(page))
	if got.Code != http.StatusOK {
		t.Fatalf("GET %s = %d", page, got.Code)
	}
	return location, got.Body.String()
}

func TestTheGoalsTabListsActiveAndParkedGoals(t *testing.T) {
	body := withGoals("Sail <well>", "Shed", "Music", "Chess").serve(get("/settings?tab=goals")).Body.String()
	if !strings.Contains(body, `id="tab-goals" data-tab="goals">`) {
		t.Fatal("?tab=goals does not open Goals")
	}
	if g := goalItem(t, body, 1); !strings.Contains(g, "Sail &lt;well&gt;") || !strings.Contains(g, "Because Sail") || !strings.Contains(g, `action="/settings/goals/1/park"`) {
		t.Errorf("active Goal: %s", g)
	}
	if g := goalItem(t, body, 4); !strings.Contains(g, "Chess") || !strings.Contains(g, `action="/settings/goals/4/activate"`) {
		t.Errorf("Parked Goal: %s", g)
	}
	if strings.Contains(body, "Which one should be Parked") {
		t.Error("the page asks which to Park unasked")
	}
}

func TestAGoalIsAddedActiveOrParked(t *testing.T) {
	f := newFixture()
	if to, body := submit(t, f, "/settings/goals", url.Values{"title": {" Learn  sailing "}, "why": {"A trip"}, "active": {"1"}}); !strings.HasPrefix(to, "/settings?tab=goals&done=") ||
		!strings.Contains(body, "next Evening Set") {
		t.Fatalf("redirected to %q", to)
	}
	submit(t, f, "/settings/goals", url.Values{"title": {"Shed"}, "why": {"Bikes"}, "active": {"0"}})
	if l := f.goals.list; len(l) != 2 || l[0].Text != (goals.Text{Title: "Learn sailing", Why: "A trip"}) || !l[0].Active || l[1].Active {
		t.Fatalf("stored %+v", l)
	}
}

func TestAFourthActiveGoalAsksWhichToPark(t *testing.T) {
	f := withGoals("Sail", "Shed", "Music")
	// Adding keeps what was written, Parked, and asks.
	to, body := submit(t, f, "/settings/goals", url.Values{"title": {"Chess"}, "why": {"Fun"}, "active": {"1"}})
	if to != "/settings?tab=goals&swap=4#goal-4" || len(f.goals.list) != 4 || f.goals.list[3].Active {
		t.Fatalf("redirected to %q with %+v", to, f.goals.list)
	}
	g := goalItem(t, body, 4)
	for _, want := range []string{"Which one should be Parked", `name="park" value="1"`, `name="park" value="2"`, `name="park" value="3"`} {
		if !strings.Contains(g, want) {
			t.Fatalf("the question lacks %q:\n%s", want, g)
		}
	}
	// So does making a Parked one active.
	if to, _ := submit(t, f, "/settings/goals/4/activate", nil); to != "/settings?tab=goals&swap=4#goal-4" {
		t.Fatalf("redirected to %q", to)
	}
	// The answer swaps the two, once however often it is tapped.
	for range 2 {
		if _, body := submit(t, f, "/settings/goals/4/activate", url.Values{"park": {"2"}}); strings.Contains(body, "Which one should be Parked") {
			t.Fatal("still asking after the answer")
		}
		if active := f.goals.list.Active(); len(active) != 3 || active[1].Title != "Music" || active[2].Title != "Chess" {
			t.Fatalf("active = %+v", active)
		}
	}
}

// A place freed elsewhere meanwhile leaves nothing to ask.
func TestWithAFreePlaceNothingIsAsked(t *testing.T) {
	f := withGoals("Sail", "Shed", "Music", "Chess")
	f.goals.Park(context.Background(), 1)
	if body := f.serve(get("/settings?tab=goals&swap=4")).Body.String(); strings.Contains(body, "Which one should be Parked") {
		t.Error("asks which to Park with a place free")
	}
}

func TestAGoalIsRewordedParkedAndRemoved(t *testing.T) {
	f := withGoals("Sail", "Shed")
	submit(t, f, "/settings/goals/1", url.Values{"title": {"Sail far"}, "why": {"Spring"}})
	submit(t, f, "/settings/goals/1/park", nil)
	if g := f.goals.list[0]; g.Text != (goals.Text{Title: "Sail far", Why: "Spring"}) || g.Active {
		t.Fatalf("Goal = %+v", g)
	}
	// Removing twice is a double tap, not an error.
	for range 2 {
		submit(t, f, "/settings/goals/2/remove", nil)
	}
	if len(f.goals.list) != 1 {
		t.Fatalf("Goals = %+v", f.goals.list)
	}
}

func TestBadGoalFormsChangeNothing(t *testing.T) {
	f := withGoals("Sail")
	good := url.Values{"title": {"x"}, "why": {"y"}}
	for _, c := range []struct {
		path   string
		form   url.Values
		status int
	}{
		{"/settings/goals", url.Values{"title": {"x"}, "why": {" "}}, http.StatusBadRequest},
		{"/settings/goals/1", url.Values{"title": {""}, "why": {"y"}}, http.StatusBadRequest},
		{"/settings/goals/1/activate", url.Values{"park": {"x"}}, http.StatusBadRequest},
		{"/settings/goals/9", good, http.StatusNotFound},
		{"/settings/goals/9/park", nil, http.StatusNotFound},
		{"/settings/goals/9/activate", nil, http.StatusNotFound},
		{"/settings/goals/x/park", nil, http.StatusNotFound},
	} {
		if w := f.serve(post(c.path, c.form)); w.Code != c.status {
			t.Errorf("POST %s %v = %d, want %d", c.path, c.form, w.Code, c.status)
		}
	}
	if len(f.goals.list) != 1 || f.goals.list[0].Title != "Sail" || !f.goals.list[0].Active {
		t.Errorf("Goals = %+v", f.goals.list)
	}
}
