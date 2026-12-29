package pwa

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/eveningset/eveningsettest"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/preferences"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/telemetry"
)

const articleID = "3f2b8c1e-0a4d-4c8e-9a51-2b7f0e6d9c10"

type fakeEditions struct {
	artifact digestartifact.Artifact
	found    bool
	// past are persisted Editions, in any order.
	past []digestartifact.Artifact
}

func (f *fakeEditions) Latest(context.Context) (digestartifact.Artifact, bool, error) {
	return f.artifact, f.found, nil
}

func (f *fakeEditions) Find(_ context.Context, day time.Time) (digestartifact.Artifact, bool, error) {
	for _, a := range f.past {
		if a.Date.Equal(day) {
			return a, true, nil
		}
	}
	return digestartifact.Artifact{}, false, nil
}

func (f *fakeEditions) List(context.Context) ([]EditionEntry, error) {
	var out []EditionEntry
	for _, a := range f.past {
		out = append(out, EditionEntry{Date: a.Date, Subject: a.Subject, SelectedCount: a.SelectedCount})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	return out, nil
}

type fakeArticles map[string]Article

func (f fakeArticles) Article(_ context.Context, id string) (Article, error) {
	a, ok := f[id]
	if !ok {
		return Article{}, preferenceexport.ErrNotFound
	}
	return a, nil
}

type fakeOpens struct {
	opened map[string]time.Time
}

func (f *fakeOpens) Open(_ context.Context, id string) (string, time.Time, error) {
	if f.opened == nil {
		f.opened = map[string]time.Time{}
	}
	if _, ok := f.opened[id]; !ok {
		f.opened[id] = time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	}
	return "https://example.com/a", f.opened[id], nil
}

type fakeVotes map[string]string

func (f fakeVotes) SetCurrent(_ context.Context, id, vote string) (time.Time, error) {
	f[id] = vote
	return time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), nil
}

type fakeScores struct{ events []telemetry.ScoreEvent }

func (f *fakeScores) Emit(_ context.Context, e telemetry.ScoreEvent) error {
	f.events = append(f.events, e)
	return nil
}

type fakeSourceStore struct{ typed []sources.Typed }

func (f *fakeSourceStore) Types(context.Context) ([]sources.Typed, error) { return f.typed, nil }
func (f *fakeSourceStore) SetType(_ context.Context, t sources.Typed) error {
	for i := range f.typed {
		if f.typed[i].ID == t.ID {
			f.typed[i].Type = t.Type
			return nil
		}
	}
	f.typed = append(f.typed, t)
	return nil
}

type fakeFeeds []sources.Feed

func (f fakeFeeds) Feeds(context.Context) ([]sources.Feed, error) { return f, nil }

// fakeProfiles stores versions oldest first; a version's ID is its position.
type fakeProfiles struct{ versions []preferences.Version }

func (f *fakeProfiles) Current(context.Context) (string, error) {
	if len(f.versions) == 0 {
		return "", preferences.ErrNoProfile
	}
	return f.versions[len(f.versions)-1].Content, nil
}
func (f *fakeProfiles) Save(_ context.Context, text, source string) (bool, error) {
	if cur, _ := f.Current(context.Background()); cur == text {
		return false, nil
	}
	f.versions = append(f.versions, preferences.Version{ID: int64(len(f.versions) + 1), Content: text, Source: source})
	return true, nil
}
func (f *fakeProfiles) Versions(_ context.Context, limit int) ([]preferences.Version, error) {
	var out []preferences.Version
	for i := len(f.versions) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, f.versions[i])
	}
	return out, nil
}
func (f *fakeProfiles) Version(_ context.Context, id int64) (preferences.Version, error) {
	if id < 1 || int(id) > len(f.versions) {
		return preferences.Version{}, preferences.ErrNoVersion
	}
	return f.versions[id-1], nil
}

type fixture struct {
	editions *fakeEditions
	articles fakeArticles
	opens    *fakeOpens
	votes    fakeVotes
	scores   *fakeScores
	types    *fakeSourceStore
	profiles *fakeProfiles
	feeds    fakeFeeds

	stories       *fakeStories
	storySettings *fakeStorySettings
	writeUps      fakeWriteUps
	sections      *fakeSections
	threads       fakeThreads
	read          fakeReadState
	search        *fakeSearch
	happenings    fakeHappenings
	goals         *fakeGoals
	evening       Evening
	notification  EveningNotification
	now           time.Time
}

func newFixture() *fixture {
	return &fixture{
		editions: &fakeEditions{},
		articles: fakeArticles{articleID: {
			ID: articleID, Title: "Alpha <rises>", CanonicalURL: "https://www.alpha.example/story",
			Summary: `{"kind":"news","claims":["Alpha claim one.","Alpha claim two.","Alpha claim three."]}`,
			Tags:    []string{"economy"}, Score: 4,
		}},
		opens:    &fakeOpens{},
		votes:    fakeVotes{},
		scores:   &fakeScores{},
		types:    &fakeSourceStore{},
		profiles: &fakeProfiles{},

		stories:       newFakeStories(),
		storySettings: &fakeStorySettings{min: 2},
		writeUps:      fakeWriteUps{},
		sections:      &fakeSections{},
		threads:       fakeThreads{},
		goals:         &fakeGoals{},
		notification:  eveningset.NewNotifier(nil, &eveningsettest.Memory{}, &eveningsettest.Settings{}, ""),
	}
}

func (f *fixture) serve(r *http.Request) *httptest.ResponseRecorder {
	var searcher Searcher
	if f.search != nil {
		searcher = f.search
	}
	var feeds Feeds
	if f.feeds != nil {
		feeds = f.feeds
	}
	var storySettings StorySettings
	if f.storySettings != nil {
		storySettings = f.storySettings
	}
	app := New(Deps{
		Editions:    f.editions,
		Articles:    f.articles,
		Opens:       f.opens,
		Votes:       f.votes,
		Sources:     f.types,
		Feeds:       feeds,
		Preferences: preferences.NewService(f.profiles, nil, nil),
		Scores:      f.scores,

		Stories:       f.stories,
		StorySettings: storySettings,
		WriteUps:      f.writeUps,
		Sections:      f.sections,
		Threads:       f.threads,
		ReadState:     f.read,
		Search:        searcher,
		Happenings:    f.happenings,
		Goals:         f.goals,
		Evening:       f.evening,
		Notification:  f.notification,
		Now:           func() time.Time { return f.now },
	})
	router := chi.NewRouter()
	app.Register(router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func get(path string) *http.Request { return httptest.NewRequest(http.MethodGet, path, nil) }

// post is a same-origin form submission, as the PWA's own pages send.
func post(path string, form url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return r
}

func TestTheManifestMakesTheEditionAnInstallableStandaloneApp(t *testing.T) {
	w := newFixture().serve(get("/manifest.webmanifest"))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/manifest+json") {
		t.Fatalf("status %d, content type %q", w.Code, w.Header().Get("Content-Type"))
	}
	var m struct {
		Icons []struct{ Src, Sizes string } `json:"icons"`
	}
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw["start_url"] != "/" || raw["display"] != "standalone" || raw["name"] == "" {
		t.Fatalf("manifest = %v", raw)
	}
	// Chrome on Android paints the installed app's navigation bar from the
	// manifest's theme_color alone; it must be the dark paper, or the bar
	// shows as a white strip under the dark page.
	if raw["theme_color"] != "#121212" {
		t.Fatalf("theme_color = %v, want the dark paper #121212", raw["theme_color"])
	}
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	sizes := map[string]bool{}
	for _, icon := range m.Icons {
		sizes[icon.Sizes] = true
		if iw := newFixture().serve(get(icon.Src)); iw.Code != http.StatusOK || iw.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("icon %s: status %d, %q", icon.Src, iw.Code, iw.Header().Get("Content-Type"))
		}
	}
	if !sizes["192x192"] || !sizes["512x512"] {
		t.Fatalf("icons = %+v, want 192 and 512", m.Icons)
	}
}

func TestTheServiceWorkerIsServedFromTheRootScopeAndNeverCached(t *testing.T) {
	w := newFixture().serve(get("/sw.js"))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("status %d, content type %q", w.Code, w.Header().Get("Content-Type"))
	}
	if w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("Cache-Control = %q; a cached worker would delay updates", w.Header().Get("Cache-Control"))
	}
	// Pre-caching an Article page must not count as an Open.
	if !strings.Contains(w.Body.String(), PrefetchHeader) {
		t.Fatalf("the worker does not mark its prefetches with %s", PrefetchHeader)
	}
}
