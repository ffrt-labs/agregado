package ai

import (
	"context"
	"errors"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/domain"
	"github.com/felipeafreitas/agregado/internal/happenings"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// noNetwork fails the test on any HTTP request made through the default
// transport, which every provider's client uses.
func noNetwork(t *testing.T) {
	t.Helper()
	saved := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Errorf("network call to %s", r.URL)
		return nil, errors.New("no network in this test")
	})
	t.Cleanup(func() { http.DefaultTransport = saved })
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fakeProvider routes every operation to the fake, with no credentials and
// no Langfuse.
func fakeProvider(t *testing.T) *CloudflareProvider {
	t.Helper()
	router, err := NewRouter(RouterConfig{Chat: "fake:chat", Embedding: "fake:embed"})
	if err != nil {
		t.Fatal(err)
	}
	return NewCloudflareProvider("", "", "", 0, 0, nil, WithRouter(router))
}

func TestAFakeRouteNeedsNoCredentials(t *testing.T) {
	_, err := NewRouter(RouterConfig{Chat: "fake:any", Embedding: "fake:any", Operations: "story_match=fake:judge"})
	if err != nil {
		t.Fatalf("NewRouter = %v, want a fake route to need no credentials", err)
	}
}

func TestTheFakeServesEveryChatOperationOffline(t *testing.T) {
	noNetwork(t)
	p := fakeProvider(t)
	ctx := context.Background()
	const title, content = "Bundestag passes the heating law", "Berlin's parliament passed the heating law on Friday. It takes effect in 2027."

	summary, err := p.SummarizeArticle(ctx, title, content)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(flattenSummary(summary), "Bundestag passes the heating law") {
		t.Errorf("article_summary = %q, want structured claims from the title", summary)
	}

	slug, allowed, err := p.CategorizeChecked(ctx, title, content)
	if err != nil || !allowed {
		t.Errorf("categorize = %q, allowed %v, %v; want an allowed slug", slug, allowed, err)
	}

	score, err := p.ScoreWithPreferences(ctx, title, content, "# PREFERENCES")
	if err != nil || score.Score < 1 || score.Score > 5 {
		t.Errorf("preference_score = %+v, %v", score, err)
	}
	if legacy, err := p.Score(ctx, title, content, map[string]float64{"politics": 1}); err != nil || legacy < 1 || legacy > 5 {
		t.Errorf("score = %d, %v", legacy, err)
	}

	choices, err := p.Select(ctx, []digestartifact.Candidate{
		{Article: digestartifact.Article{ID: "low", Score: 2, Title: "a"}},
		{Article: digestartifact.Article{ID: "high", Score: 5, Title: "b"}},
	})
	if err != nil || len(choices) != 2 || choices[0].ArticleID != "high" || choices[1].ArticleID != "low" {
		t.Errorf("digest_select = %+v, %v; want the supplied IDs, highest score first", choices, err)
	}

	same, err := p.StoryMatch(ctx, EventReport{Title: title, Summary: summary}, []EventReport{{Title: title, Summary: summary}, {Title: title, Summary: summary}})
	if err != nil || !same {
		t.Errorf("story_match on one report = %v, %v; want yes", same, err)
	}
	same, err = p.StoryMatch(ctx, EventReport{Title: title}, []EventReport{{Title: title}, {Title: "Apple ships a new iPhone"}})
	if err != nil || same {
		t.Errorf("story_match on a Story with an unrelated report = %v, %v; want no", same, err)
	}
	cont, err := p.Continues(ctx, ThreadReport{Title: title}, ThreadReport{Title: title + ", day two"})
	if err != nil || !cont {
		t.Errorf("continuation = %v, %v; want yes", cont, err)
	}

	items, err := p.SplitRoundup(ctx, "TLDR", "Intro.\n\n[Heating law passes](https://example.com/heat) Berlin acts.\n\n[New iPhone](https://example.com/phone) Apple ships.")
	if err != nil || len(items) != 2 || items[0].LinksTo != "https://example.com/heat" || items[1].Title != "New iPhone" {
		t.Errorf("roundup_split = %+v, %v; want one item per link", items, err)
	}

	listings, err := p.ExtractListings(ctx, "Weekend", "Intro.\n\n[Lantern walk](https://example.com/walk) Meet at the gate.\n\n[Print fair](https://example.com/fair) Many tables.",
		time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC))
	if err != nil || len(listings.Entries) != 2 || listings.Entries[1].Title != "Print fair" || listings.Entries[1].Link != "https://example.com/fair" ||
		listings.Entries[0].DateText != "Lantern walk" || !slices.Equal(listings.Entries[0].Dates, []string{"2026-12-17"}) ||
		listings.Period != (ListingsPeriod{Start: "2026-12-17", End: "2026-12-23"}) {
		t.Errorf("listings_extract = %+v, %v; want one entry per link, on successive days from publication", listings, err)
	}
	// A link followed by "| when | venue | district | description" is that
	// entry: days, a range, or words with no date in them.
	listings, err = p.ExtractListings(ctx, "Weekend", "- [Organ](https://example.com/organ) | 2026-12-19, 2026-12-20 16:00 | Lindenkirche | Friedenau | Baroque.\n"+
		"- [Rink](https://example.com/rink) | 2026-12-01 to 2027-01-03 | Platz\n- [Market](https://example.com/market) | some weekend soon",
		time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC))
	if want := []ListingsEntry{
		{Title: "Organ", Headline: "Organ", Description: "Baroque.", DateText: "2026-12-19, 2026-12-20 16:00", Dates: []string{"2026-12-19", "2026-12-20"}, Time: "16:00", Venue: "Lindenkirche", District: "Friedenau", Link: "https://example.com/organ"},
		{Title: "Rink", Headline: "Rink", DateText: "2026-12-01 to 2027-01-03", From: "2026-12-01", Until: "2027-01-03", Venue: "Platz", Link: "https://example.com/rink"},
		{Title: "Market", Headline: "Market", DateText: "some weekend soon", Link: "https://example.com/market"},
	}; err != nil || !reflect.DeepEqual(listings.Entries, want) {
		t.Errorf("listings_extract = %+v, %v; want %+v", listings.Entries, err, want)
	}

	walk := func(title string) happenings.Happening { return happenings.Happening{Title: title, Venue: "The gate"} }
	if same, err := p.SameHappening(ctx, happenings.Stored{Happening: walk("Lantern walk")}, walk("Lantern walk")); err != nil || !same {
		t.Errorf("happening_match on one walk = %v, %v; want yes", same, err)
	}
	if same, err := p.SameHappening(ctx, happenings.Stored{Happening: walk("Lantern walk")}, walk("Print fair")); err != nil || same {
		t.Errorf("happening_match on a walk and a fair = %v, %v; want no", same, err)
	}

	for article, want := range map[string]int64{"Sailing in winter": 11, "How to learn a language": 11, "Ten sheds": 0} {
		if got, err := p.MatchGoal(ctx, article, "", activeGoals); err != nil || got != want {
			t.Errorf("goal_match on %q = %d, %v; want %d", article, got, err, want)
		}
	}

	in := writeups.Input{Articles: []writeups.InputArticle{
		{Ref: "A1", ArticleID: "a1", Source: "DW", Title: title, Content: content},
		{Ref: "A2", ArticleID: "a2", Source: "NYT", Title: "German parliament passes heating law", Content: content},
	}}
	draft, err := p.WriteUp(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	story := writeups.Story{ID: "s", Members: []stories.Member{{ArticleID: "a1", SourceID: "dw"}, {ArticleID: "a2", SourceID: "nyt"}}}
	if _, err := writeups.Validate(story, in, draft); err != nil {
		t.Errorf("write_up draft does not validate: %v (%+v)", err, draft)
	}

	if text, err := p.Summarize(ctx, []domain.Article{{Title: title}}); err != nil || text == "" {
		t.Errorf("summarize = %q, %v", text, err)
	}
	if text, err := p.Digest(ctx, []string{"politics: heating law"}); err != nil || text == "" {
		t.Errorf("digest = %q, %v", text, err)
	}
	if text, err := p.Reason(ctx, title, content); err != nil || text == "" {
		t.Errorf("reason = %q, %v", text, err)
	}
	const profile = "# PREFERENCES\n\nIntro.\n\n## Topics I want\n- climate\n"
	if text, err := p.RegeneratePreferences(ctx, profile, "voted up: heating law"); err != nil || text != strings.TrimSpace(profile) {
		t.Errorf("preference_regenerate = %q, %v; want the current profile back", text, err)
	}
}

func TestTheFakeIsDeterministic(t *testing.T) {
	p := fakeProvider(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		a, _ := p.SummarizeArticle(ctx, "One title", "Some content.")
		b, _ := p.SummarizeArticle(ctx, "One title", "Some content.")
		if a != b {
			t.Fatalf("article_summary differs between calls: %q vs %q", a, b)
		}
		s1, _ := p.ScoreWithPreferences(ctx, "One title", "x", "p")
		s2, _ := p.ScoreWithPreferences(ctx, "One title", "x", "p")
		if s1 != s2 {
			t.Fatalf("preference_score differs: %+v vs %+v", s1, s2)
		}
	}
	slugs := map[string]bool{}
	for _, title := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		slug, _ := p.Categorize(ctx, title, "")
		slugs[slug] = true
	}
	if len(slugs) < 2 {
		t.Errorf("categorize gave %v for eight titles; want the slug to vary with the input", slugs)
	}
}

func cosineDistance(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	return 1 - dot/(math.Sqrt(na)*math.Sqrt(nb))
}

func TestFakeEmbeddingsPutNearIdenticalTextsClose(t *testing.T) {
	noNetwork(t)
	p := fakeProvider(t)
	ctx := context.Background()
	embed := func(text string) Embedding {
		e, err := p.Embed(ctx, text)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	a := embed("Bundestag passes the heating law\nThe parliament passed the heating law on Friday.")
	again := embed("Bundestag passes the heating law\nThe parliament passed the heating law on Friday.")
	near := embed("Bundestag passes heating law\nThe parliament passed the heating law on Friday")
	far := embed("Apple ships a new iPhone\nThe phone has a better camera.")

	if a.Model != "fake:embed" {
		t.Errorf("model = %q, want fake:embed", a.Model)
	}
	if !reflect.DeepEqual(a.Vector, again.Vector) {
		t.Error("one text embeds to two vectors")
	}
	if d := cosineDistance(a.Vector, near.Vector); d > 0.2 {
		t.Errorf("near-identical texts are %.2f apart, want under 0.2", d)
	}
	if d := cosineDistance(a.Vector, far.Vector); d < 0.8 {
		t.Errorf("unrelated texts are %.2f apart, want over 0.8", d)
	}
	if empty := embed(""); slices.Equal(empty.Vector, make([]float32, len(empty.Vector))) {
		t.Error("empty text embeds to the zero vector, which has no cosine distance")
	}
}

// A template operation's variables reach the fake through the Call, beside
// the request, so ChatRequest stays the messages and controls a provider
// sends. The fake answers from them, not from the prompt text.
func TestTheFakeAnswersATemplateOperationFromItsCallVariables(t *testing.T) {
	noNetwork(t)
	router, err := NewRouter(RouterConfig{Chat: "fake:chat"})
	if err != nil {
		t.Fatal(err)
	}
	call := Call{Operation: OpCategorize, Vars: map[string]string{"title": "Bundestag passes the heating law", "allowed_slugs": "politics"}}
	got, err := router.Chat(context.Background(), call, ChatRequest{System: "Pick one of: sports", User: "Allowed: sports"})
	if err != nil || got.Content != "politics" {
		t.Errorf("categorize = %q, %v; want the slug from the variables, politics", got.Content, err)
	}
}
