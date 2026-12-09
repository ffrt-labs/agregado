package stories

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/sources"
)

// memoryStore is a fake Store. Neighbours returns the configured candidates
// that pass the query, as the SQL would.
type memoryStore struct {
	types      map[string]sources.Type
	embeddings map[string]Vector
	candidates []Candidate
	verdicts   map[[2]string]bool
	stories    map[string]string // article id -> story id
	nextStory  int
	query      NeighbourQuery
}

func newMemoryStore() *memoryStore {
	return &memoryStore{types: map[string]sources.Type{}, embeddings: map[string]Vector{}, verdicts: map[[2]string]bool{}, stories: map[string]string{}}
}

func (m *memoryStore) SourceType(_ context.Context, sourceID string) (sources.Type, error) {
	return m.types[sourceID], nil
}
func (m *memoryStore) SaveEmbedding(_ context.Context, articleID string, v Vector) error {
	m.embeddings[articleID] = v
	return nil
}
func (m *memoryStore) Neighbours(_ context.Context, articleID string, v Vector, q NeighbourQuery) ([]Candidate, error) {
	m.query = q
	var out []Candidate
	for _, c := range m.candidates {
		if c.ArticleID != articleID && c.Distance <= q.MaxDistance && Joins(c.SourceType) && len(out) < q.Limit {
			out = append(out, c)
		}
	}
	return out, nil
}
func (m *memoryStore) Linked(context.Context, string, []string) (Member, bool, error) {
	return Member{}, false, nil
}
func (m *memoryStore) LinkingItems(context.Context, string, []string) ([]Member, error) {
	return nil, nil
}
func (m *memoryStore) Verdict(_ context.Context, a, b string) (bool, bool, error) {
	v, ok := m.verdicts[[2]string{a, b}]
	return v, ok, nil
}
func (m *memoryStore) SaveVerdict(_ context.Context, a, b string, same bool) error {
	m.verdicts[[2]string{a, b}] = same
	return nil
}
func (m *memoryStore) Join(_ context.Context, articleID, neighbourID string) (string, error) {
	if id, ok := m.stories[neighbourID]; ok {
		m.stories[articleID] = id
		return id, nil
	}
	m.nextStory++
	id := "story-" + string(rune('0'+m.nextStory))
	m.stories[articleID], m.stories[neighbourID] = id, id
	return id, nil
}

type fakeEmbedder struct {
	texts []string
	err   error
}

func (f *fakeEmbedder) Embed(_ context.Context, text string) (Vector, error) {
	f.texts = append(f.texts, text)
	return Vector{Model: "cloudflare:@cf/baai/bge-m3", Values: []float32{1, 0}}, f.err
}

// fakeJudge says two reports are one event when both titles hold the same
// event marker, e.g. "[heating-law]", standing in for the model's judgement
// across languages.
type fakeJudge struct {
	pairs [][2]string
	err   error
}

func (f *fakeJudge) SameEvent(_ context.Context, a, b Report) (bool, error) {
	f.pairs = append(f.pairs, [2]string{a.Title, b.Title})
	if f.err != nil {
		return false, f.err
	}
	return marker(a.Title) != "" && marker(a.Title) == marker(b.Title), nil
}

func marker(title string) string {
	start, end := strings.Index(title, "["), strings.Index(title, "]")
	if start < 0 || end < start {
		return ""
	}
	return title[start : end+1]
}

func candidate(id, source string, typ sources.Type, title string, distance float64) Candidate {
	return Candidate{Member: Member{ArticleID: id, SourceID: source, SourceType: typ, Title: title}, Distance: distance}
}

func newService(store *memoryStore, judge *fakeJudge) (*Service, *fakeEmbedder) {
	embedder := &fakeEmbedder{}
	return NewService(store, embedder, judge, Config{}), embedder
}

func TestAGermanAndAnEnglishReportOfOneEventFormAStory(t *testing.T) {
	store := newMemoryStore()
	store.types["dw"], store.types["nyt"] = sources.Outlet, sources.Outlet
	store.candidates = []Candidate{candidate("nyt-1", "nyt", sources.Outlet, "German parliament passes heating law [heating-law]", 0.2)}
	svc, _ := newService(store, &fakeJudge{})

	storyID, err := svc.Assign(context.Background(), Article{ID: "dw-1", SourceID: "dw", Title: "Bundestag beschließt Heizungsgesetz [heating-law]"})
	if err != nil {
		t.Fatal(err)
	}
	if storyID == "" || store.stories["dw-1"] != storyID || store.stories["nyt-1"] != storyID {
		t.Errorf("story = %q, stories = %v; want both Articles in one Story", storyID, store.stories)
	}
}

func TestTwoAnnouncementsByOneCompanyStayApart(t *testing.T) {
	store := newMemoryStore()
	store.types["verge"], store.types["tc"] = sources.Outlet, sources.Outlet
	// Near in embedding space (same company, same topic), different events.
	store.candidates = []Candidate{candidate("tc-1", "tc", sources.Outlet, "OpenAI launches a browser [openai-browser]", 0.15)}
	judge := &fakeJudge{}
	svc, _ := newService(store, judge)

	storyID, err := svc.Assign(context.Background(), Article{ID: "verge-1", SourceID: "verge", Title: "OpenAI raises $40bn [openai-funding]"})
	if err != nil {
		t.Fatal(err)
	}
	if storyID != "" || len(store.stories) != 0 {
		t.Errorf("story = %q, stories = %v; want none", storyID, store.stories)
	}
	if len(judge.pairs) != 1 {
		t.Errorf("judge calls = %d, want the pair confirmed by the model", len(judge.pairs))
	}
	if same, ok := store.verdicts[[2]string{"tc-1", "verge-1"}]; !ok || same {
		t.Errorf("verdicts = %v, want a cached no, keyed in id order", store.verdicts)
	}
}

func TestAVoicesArticleNeverJoinsAStory(t *testing.T) {
	for name, typ := range map[string]sources.Type{"voice": sources.Voice, "untyped": ""} {
		store := newMemoryStore()
		store.types["blog"] = typ
		store.types["nyt"] = sources.Outlet
		store.candidates = []Candidate{candidate("nyt-1", "nyt", sources.Outlet, "Heating law [heating-law]", 0.1)}
		judge := &fakeJudge{}
		svc, embedder := newService(store, judge)

		storyID, err := svc.Assign(context.Background(), Article{ID: "blog-1", SourceID: "blog", Title: "My take on the heating law [heating-law]"})
		if err != nil {
			t.Fatal(err)
		}
		if storyID != "" || len(store.stories) != 0 || len(judge.pairs) != 0 {
			t.Errorf("%s: story %q, stories %v, judge calls %d; want none", name, storyID, store.stories, len(judge.pairs))
		}
		// Still embedded: typing the Source later makes it findable, and
		// search over past Editions needs it.
		if len(embedder.texts) != 1 || store.embeddings["blog-1"].Model == "" {
			t.Errorf("%s: Voice Article not embedded", name)
		}
	}
}

func TestAVoiceNeighbourIsNeverACandidate(t *testing.T) {
	store := newMemoryStore()
	store.types["nyt"] = sources.Outlet
	store.candidates = []Candidate{candidate("blog-1", "blog", sources.Voice, "Heating law [heating-law]", 0.05)}
	judge := &fakeJudge{}
	svc, _ := newService(store, judge)
	if storyID, _ := svc.Assign(context.Background(), Article{ID: "nyt-1", SourceID: "nyt", Title: "Heating law [heating-law]"}); storyID != "" || len(judge.pairs) != 0 {
		t.Errorf("story %q, judge calls %d; a Voice's Article was a candidate", storyID, len(judge.pairs))
	}
}

func TestAnArticleJoinsTheNearestConfirmedNeighboursStory(t *testing.T) {
	store := newMemoryStore()
	store.types["a"], store.types["b"], store.types["c"] = sources.Outlet, sources.Outlet, sources.Roundup
	store.stories["b-1"] = "story-existing"
	store.candidates = []Candidate{
		candidate("x-1", "x", sources.Outlet, "Unrelated [other]", 0.1),
		candidate("b-1", "b", sources.Outlet, "Heating law [heating-law]", 0.2),
		candidate("c-1", "c", sources.Roundup, "Heating law item [heating-law]", 0.3),
	}
	judge := &fakeJudge{}
	svc, _ := newService(store, judge)
	storyID, err := svc.Assign(context.Background(), Article{ID: "a-1", SourceID: "a", Title: "Heizungsgesetz [heating-law]"})
	if err != nil {
		t.Fatal(err)
	}
	if storyID != "story-existing" {
		t.Errorf("story = %q, want the confirmed neighbour's", storyID)
	}
	if len(judge.pairs) != 2 {
		t.Errorf("judge calls = %d, want 2: stop at the first confirmed neighbour", len(judge.pairs))
	}
}

func TestACachedVerdictIsNeverAskedAgain(t *testing.T) {
	store := newMemoryStore()
	store.types["a"], store.types["b"] = sources.Outlet, sources.Outlet
	store.verdicts[[2]string{"a-1", "b-1"}] = true
	store.candidates = []Candidate{candidate("b-1", "b", sources.Outlet, "whatever", 0.2)}
	judge := &fakeJudge{}
	svc, _ := newService(store, judge)
	storyID, err := svc.Assign(context.Background(), Article{ID: "a-1", SourceID: "a", Title: "something"})
	if err != nil {
		t.Fatal(err)
	}
	if storyID == "" || len(judge.pairs) != 0 {
		t.Errorf("story %q, judge calls %d; want the cached yes used", storyID, len(judge.pairs))
	}
}

func TestTheEmbeddedTextIsTheTitleAndSummaryClaims(t *testing.T) {
	store := newMemoryStore()
	svc, embedder := newService(store, &fakeJudge{})
	_, err := svc.Assign(context.Background(), Article{ID: "a", SourceID: "s", Title: "Bundestag beschließt Heizungsgesetz",
		Summary: `{"kind":"news","claims":["Der Bundestag hat das Gesetz beschlossen.","Es gilt ab 2027."],"entities":["Bundestag"]}`})
	if err != nil {
		t.Fatal(err)
	}
	want := "Bundestag beschließt Heizungsgesetz\nDer Bundestag hat das Gesetz beschlossen.\nEs gilt ab 2027."
	if len(embedder.texts) != 1 || embedder.texts[0] != want {
		t.Errorf("embedded %q, want %q", embedder.texts, want)
	}
}

func TestNeighboursAreSoughtInTheRecentWindowWithTheSameModel(t *testing.T) {
	store := newMemoryStore()
	store.types["s"] = sources.Outlet
	svc := NewService(store, &fakeEmbedder{}, &fakeJudge{}, Config{MaxDistance: 0.3, Neighbours: 4, Lookback: 48 * time.Hour})
	if _, err := svc.Assign(context.Background(), Article{ID: "a", SourceID: "s", Title: "t"}); err != nil {
		t.Fatal(err)
	}
	if store.query != (NeighbourQuery{MaxDistance: 0.3, Limit: 4, Lookback: 48 * time.Hour}) {
		t.Errorf("query = %+v", store.query)
	}
	defaults := NewService(store, &fakeEmbedder{}, &fakeJudge{}, Config{})
	defaults.Assign(context.Background(), Article{ID: "a", SourceID: "s", Title: "t"})
	if store.query.MaxDistance <= 0 || store.query.Limit <= 0 || store.query.Lookback <= 0 {
		t.Errorf("default query = %+v", store.query)
	}
}

func TestAFailedJudgeCallIsNotCached(t *testing.T) {
	store := newMemoryStore()
	store.types["a"], store.types["b"] = sources.Outlet, sources.Outlet
	store.candidates = []Candidate{candidate("b-1", "b", sources.Outlet, "x", 0.2)}
	svc, _ := newService(store, &fakeJudge{err: errors.New("quota")})
	if _, err := svc.Assign(context.Background(), Article{ID: "a-1", SourceID: "a", Title: "x"}); err == nil {
		t.Error("a failed judge call returned no error")
	}
	if len(store.verdicts) != 0 {
		t.Errorf("verdicts = %v, want none cached", store.verdicts)
	}
}

func TestAFailedEmbeddingStopsBeforeMatching(t *testing.T) {
	store := newMemoryStore()
	store.types["a"] = sources.Outlet
	judge := &fakeJudge{}
	svc := NewService(store, &fakeEmbedder{err: errors.New("down")}, judge, Config{})
	if _, err := svc.Assign(context.Background(), Article{ID: "a-1", SourceID: "a", Title: "x"}); err == nil {
		t.Error("a failed embedding returned no error")
	}
	if len(store.embeddings) != 0 || len(judge.pairs) != 0 {
		t.Error("matching went on without an embedding")
	}
}
