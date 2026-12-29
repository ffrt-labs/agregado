package seed

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/ai"
	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/happenings"
	"github.com/felipeafreitas/agregado/internal/ingestion/fetch"
	"github.com/felipeafreitas/agregado/internal/preferences"
	"github.com/felipeafreitas/agregado/internal/sources"
)

const secret = "s3cret"

// agregado is a local Agregado: the real enrich handler on the fake model
// provider over an in-memory Article Index, and the other private routes as
// their handlers answer (internal/preferences, internal/digestartifact,
// internal/api's /f/{id}/{vote}).
type agregado struct {
	t        *testing.T
	mu       sync.Mutex
	records  map[string]articleindex.Record // by canonical URL
	profile  string
	puts     int
	votes    map[string]string // Article id -> vote
	editions map[string]int    // date -> builds
	types    map[string]sources.Typed
	listed   []happenings.Listed
	aged     map[string]time.Duration // Article id -> how long ago
	goals    goals.List
	server   *httptest.Server
}

func newAgregado(t *testing.T) *agregado {
	a := &agregado{t: t, records: map[string]articleindex.Record{}, votes: map[string]string{}, editions: map[string]int{}, types: map[string]sources.Typed{}, aged: map[string]time.Duration{}}
	router, err := ai.NewRouter(ai.RouterConfig{Chat: "fake:chat", Embedding: "fake:embed"})
	if err != nil {
		t.Fatal(err)
	}
	provider := ai.NewCloudflareProvider("", "", "", 0, 0, nil, ai.WithRouter(router))
	model := articleindex.NewCloudflareModel(provider)
	enrich := articleindex.NewHandler(secret, articleindex.NewService(a, a, model, a, articleindex.WithRoundups(a, model), articleindex.WithListings(a, model, a, model, a)))

	r := chi.NewRouter()
	private := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Enrichment-Secret") != secret {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}
	r.Post("/api/private/articles/enrich", enrich.Handle)
	r.Get("/api/private/preferences", private(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.profile == "" {
			http.Error(w, "no preference profile has been stored yet", http.StatusNotFound)
			return
		}
		io.WriteString(w, a.profile)
	}))
	r.Put("/api/private/preferences", private(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.puts++
		changed := a.profile != string(body)
		a.profile = string(body)
		json.NewEncoder(w).Encode(map[string]bool{"changed": changed})
	}))
	r.Get("/f/{id}/{vote}", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.votes[chi.URLParam(r, "id")] = chi.URLParam(r, "vote")
		io.WriteString(w, "<p>Thanks</p>")
	})
	r.Post("/api/private/digests/{date}", private(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		date := chi.URLParam(r, "date")
		a.editions[date]++
		if a.editions[date] == 1 {
			w.WriteHeader(http.StatusCreated)
		}
		json.NewEncoder(w).Encode(map[string]any{"ID": "1", "Date": date + "T00:00:00Z", "CandidateCount": len(a.records), "SelectedCount": 3})
	}))
	a.server = httptest.NewServer(r)
	t.Cleanup(a.server.Close)
	return a
}

// articleindex.Store, keyed by canonical URL as article_index is.
func (a *agregado) Create(_ context.Context, r articleindex.Record) (articleindex.Record, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if existing, ok := a.records[r.CanonicalURL]; ok {
		return existing, false, nil
	}
	r.ID = fmt.Sprintf("art-%d", len(a.records)+1)
	r.Status = articleindex.Processing
	a.records[r.CanonicalURL] = r
	return r, true, nil
}
func (a *agregado) Complete(_ context.Context, r articleindex.Record) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	r.Status = articleindex.Complete
	a.records[r.CanonicalURL] = r
	return nil
}
func (a *agregado) CompleteIssue(_ context.Context, id string) error {
	return a.set(id, articleindex.Complete)
}
func (a *agregado) Fail(_ context.Context, id, _ string) error { return a.set(id, articleindex.Failed) }

// Overlapping is articleindex.HappeningStore. The seed has one Listings
// issue, so nothing is stored before it.
func (a *agregado) Overlapping(context.Context, time.Time, time.Time) ([]happenings.Stored, error) {
	return nil, nil
}

// SaveHappenings is articleindex.HappeningStore.
func (a *agregado) SaveHappenings(_ context.Context, id string, found []happenings.Happening) error {
	a.mu.Lock()
	for _, h := range found {
		a.listed = append(a.listed, happenings.Listed{Happening: h})
	}
	a.mu.Unlock()
	return a.set(id, articleindex.Complete)
}

// Resolve keeps a Happening's link: dev-safe's proxy lets none be followed.
func (a *agregado) Resolve(context.Context, string) (string, error) {
	return "", fmt.Errorf("no network in seed")
}
func (a *agregado) set(id string, s articleindex.Status) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for url, r := range a.records {
		if r.ID == id {
			r.Status = s
			a.records[url] = r
		}
	}
	return nil
}

// Fetch fails the test: seeded Articles carry their content.
func (a *agregado) Fetch(_ context.Context, url string) (fetch.Result, error) {
	a.t.Errorf("Enrichment fetched %s; seed must send the content", url)
	return fetch.Result{}, fmt.Errorf("no fetch in seed")
}

// Read serves the profile Enrichment scores against.
func (a *agregado) Read(context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.profile == "" {
		return "", fmt.Errorf("no preference profile has been stored yet")
	}
	return a.profile, nil
}

// SourceType answers from the types seed stored.
func (a *agregado) SourceType(_ context.Context, id string) (sources.Type, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.types[id].Type, nil
}

// SetType is the seed's Source type writer (storage.SourceTypeRepo).
func (a *agregado) SetType(_ context.Context, t sources.Typed) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.types[t.ID] = t
	return nil
}

// Backdate and the Goals are what seed writes straight to the database.
func (a *agregado) Backdate(_ context.Context, id string, by time.Duration) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.editions) > 0 {
		a.t.Error("backdated after the Edition was built: it could be in it")
	}
	a.aged[id] += by
	return nil
}
func (a *agregado) Goals(context.Context) (goals.List, error) { return a.goals, nil }
func (a *agregado) Add(_ context.Context, text goals.Text, active bool) (goals.Goal, error) {
	g := goals.Goal{ID: int64(len(a.goals) + 1), Text: text, Active: active}
	a.goals = append(a.goals, g)
	return g, nil
}

func (a *agregado) seeder() Seeder {
	return Seeder{BaseURL: a.server.URL, Secret: secret, HTTP: a.server.Client(), Sources: a, Articles: a, Goals: a,
		Today: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)}
}

func (a *agregado) count(status articleindex.Status) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, r := range a.records {
		if r.Status == status {
			n++
		}
	}
	return n
}

func loadSet(t *testing.T) Set {
	t.Helper()
	set, err := Load(newsletters)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestRunSeedsSourcesArticlesFeedbackAndAnEdition(t *testing.T) {
	a := newAgregado(t)
	set := loadSet(t)
	report, err := a.seeder().Run(context.Background(), set)
	if err != nil {
		t.Fatal(err)
	}

	if len(a.types) != len(set.Sources) || a.types["9001"].Type != sources.Outlet || a.types["9001"].Title != "Deutsche Welle" {
		t.Errorf("types = %v; want every Source typed, 9001 an Outlet named Deutsche Welle", a.types)
	}
	if a.puts != 1 || !strings.HasPrefix(a.profile, "# PREFERENCES") {
		t.Errorf("profile put %d times: %q; want one PREFERENCES profile", a.puts, a.profile)
	}
	// Every Entry is an Article, plus the two Roundup issues' five items.
	if failed := a.count(articleindex.Failed); failed != 0 {
		t.Errorf("%d Articles failed enrichment", failed)
	}
	if got, want := a.count(articleindex.Complete), len(set.Entries)+5; got != want {
		t.Errorf("%d complete records; want %d", got, want)
	}
	if report.Created != len(set.Entries) || report.Existing != 0 {
		t.Errorf("report = %+v; want %d created, none existing", report, len(set.Entries))
	}
	for _, e := range set.Entries {
		if e.Vote == "" {
			continue
		}
		id := a.records[e.URL].ID
		if a.votes[id] != e.Vote {
			t.Errorf("%q (%s) has vote %q; want %q", e.Title, id, a.votes[id], e.Vote)
		}
	}
	if a.editions["2026-12-15"] != 1 || report.Edition != "2026-12-15" || !report.EditionCreated {
		t.Errorf("editions = %v, report = %+v; want the 2026-12-15 Edition built once", a.editions, report)
	}
}

// The seeded Listings issue fills each group of Coming Up, whatever day the
// seed runs: its dates are counted from today.
func TestRunSeedsEveryGroupOfComingUp(t *testing.T) {
	for _, today := range []time.Time{
		time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 30, 23, 30, 0, 0, time.UTC), // already the 31st in Berlin
		time.Date(2026, 3, 29, 0, 10, 0, 0, time.UTC),
	} {
		a := newAgregado(t)
		s := a.seeder()
		s.Today = today
		if _, err := s.Run(context.Background(), loadSet(t)); err != nil {
			t.Fatal(err)
		}
		up := happenings.ComingUp(a.listed, today)
		if len(up.Days) < 2 || len(up.Running) < 2 || len(up.Unclear) != 1 {
			t.Errorf("on %s: %d days, %d running, %d date unclear; want every group filled:\n%+v", today, len(up.Days), len(up.Running), len(up.Unclear), a.listed)
			continue
		}
		if !up.Days[0].Day.Equal(happenings.Day(today)) {
			t.Errorf("on %s the first day is %s, want today", today, up.Days[0].Day)
		}
		for _, h := range a.listed {
			if h.URL == "" || h.Announced.URL != h.URL {
				t.Errorf("%q links to %q, announced with %q; want the issue's link as both", h.Title, h.URL, h.Announced.URL)
			}
		}
	}
}

func TestRunTwiceDuplicatesNothing(t *testing.T) {
	a := newAgregado(t)
	set := loadSet(t)
	if _, err := a.seeder().Run(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	before := len(a.records)
	report, err := a.seeder().Run(context.Background(), set)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.records) != before {
		t.Errorf("%d records after the second run; want %d", len(a.records), before)
	}
	if report.Created != 0 || report.Existing != len(set.Entries) {
		t.Errorf("second report = %+v; want all %d existing", report, len(set.Entries))
	}
	if a.puts != 1 {
		t.Errorf("profile put %d times; want once", a.puts)
	}
	if report.EditionCreated {
		t.Error("second run built a new Edition; want the existing one")
	}
}

// For the Evening Set: a Goal, and Articles older than the Edition's window,
// which are what a Discovery is made of. A second run ages nothing further.
func TestRunSeedsAGoalAndArticlesTheEditionPassesOver(t *testing.T) {
	a := newAgregado(t)
	set := loadSet(t)
	for range 2 {
		if _, err := a.seeder().Run(context.Background(), set); err != nil {
			t.Fatal(err)
		}
		clear(a.editions)
	}
	if len(a.goals) != 1 || !a.goals[0].Active {
		t.Errorf("Goals = %+v", a.goals)
	}
	aged := 0
	for _, e := range set.Entries {
		by := a.aged[a.records[e.URL].ID]
		if by != time.Duration(e.AgeDays)*24*time.Hour {
			t.Errorf("%q is %v old, want %d days", e.Title, by, e.AgeDays)
		}
		if e.AgeDays == 0 {
			continue
		}
		aged++
		if by <= digestartifact.FallbackLookback || by >= eveningset.DiscoveryWindow {
			t.Errorf("%q is %v old: the Edition could show it, or no Evening Set would", e.Title, by)
		}
	}
	if aged < 2 {
		t.Errorf("%d old Articles, want one for each kind of Discovery", aged)
	}
}

func TestRunKeepsTheGoalsAlreadyThere(t *testing.T) {
	a := newAgregado(t)
	a.goals = goals.List{{ID: 9, Text: goals.Text{Title: "Mine"}}}
	if _, err := a.seeder().Run(context.Background(), loadSet(t)); err != nil {
		t.Fatal(err)
	}
	if len(a.goals) != 1 {
		t.Errorf("Goals = %+v", a.goals)
	}
}

func TestRunKeepsAProfileAlreadyThere(t *testing.T) {
	a := newAgregado(t)
	a.profile = "# PREFERENCES\n\n## Topics I want\n- birds\n\n## Topics I skip\n\n## Sources I trust\n\n## Kinds of articles I skip\n"
	if _, err := a.seeder().Run(context.Background(), loadSet(t)); err != nil {
		t.Fatal(err)
	}
	if a.puts != 0 {
		t.Errorf("profile put %d times; want the reader's kept", a.puts)
	}
}

func TestProfileIsAValidPreferenceProfile(t *testing.T) {
	if _, err := preferences.Validate(Profile); err != nil {
		t.Errorf("Profile does not validate: %v", err)
	}
}

func TestRunStopsOnAWrongSecret(t *testing.T) {
	a := newAgregado(t)
	s := a.seeder()
	s.Secret = "wrong"
	_, err := s.Run(context.Background(), loadSet(t))
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("Run = %v; want a 401 error", err)
	}
	if len(a.records) != 0 {
		t.Errorf("%d records; want none", len(a.records))
	}
}
