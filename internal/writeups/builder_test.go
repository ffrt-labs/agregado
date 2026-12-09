package writeups

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

type memoryStore struct {
	mu    sync.Mutex
	saved map[string]WriteUp // by date + story id
	saves int
}

func newMemoryStore() *memoryStore { return &memoryStore{saved: map[string]WriteUp{}} }

func (s *memoryStore) WriteUps(_ context.Context, day time.Time) (map[string]WriteUp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]WriteUp{}
	for key, w := range s.saved {
		if strings.HasPrefix(key, day.Format("2006-01-02")+"/") {
			out[w.StoryID] = w
		}
	}
	return out, nil
}

func (s *memoryStore) SaveWriteUp(_ context.Context, day time.Time, w WriteUp) (WriteUp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := day.Format("2006-01-02") + "/" + w.StoryID
	if existing, ok := s.saved[key]; ok {
		return existing, nil
	}
	s.saves++
	s.saved[key] = w
	return w, nil
}

// citingModel cites every Article it is given in one summary claim.
type citingModel struct {
	mu       sync.Mutex
	inputs   []Input
	fail     map[string]bool // by first Article id
	inFlight int
	maxSeen  int
	wait     time.Duration
	block    bool
}

func (m *citingModel) WriteUp(ctx context.Context, in Input) (Draft, error) {
	m.mu.Lock()
	m.inputs = append(m.inputs, in)
	m.inFlight++
	if m.inFlight > m.maxSeen {
		m.maxSeen = m.inFlight
	}
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.inFlight--; m.mu.Unlock() }()
	if m.block {
		<-ctx.Done()
		return Draft{}, ctx.Err()
	}
	time.Sleep(m.wait)
	if m.fail[in.Articles[0].ArticleID] {
		return Draft{}, errors.New("model failed")
	}
	var refs []string
	for _, a := range in.Articles {
		refs = append(refs, a.Ref)
	}
	var highlights []DraftHighlight
	for _, title := range []string{"One", "Two", "Three"} {
		highlights = append(highlights, DraftHighlight{Title: title, Text: "A fact.", Cites: refs})
	}
	return Draft{Summary: [][]DraftClaim{{{Text: "What happened to " + in.Articles[0].Title + ". More.", Cites: refs}}}, Highlights: highlights}, nil
}

type stubReader struct{}

func (stubReader) Read(_ context.Context, m stories.Member) Content {
	return Content{Text: "Content of " + m.Title, From: FromFetch, Images: []Picture{{URL: "https://img/" + m.ArticleID, Alt: m.Title}}}
}

func story(id string) Story {
	return Story{ID: id, Members: []stories.Member{
		{ArticleID: id + "-a", SourceID: "1", SourceTitle: "DW", SourceType: sources.Outlet, Title: id + " first"},
		{ArticleID: id + "-b", SourceID: "2", SourceTitle: "NYT", SourceType: sources.Outlet, Title: id + " second"},
	}}
}

var day = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)

func TestBuildWritesEachStoryFromItsArticlesContent(t *testing.T) {
	store, model := newMemoryStore(), &citingModel{}
	got, err := NewBuilder(model, stubReader{}, store, Config{}).Build(context.Background(), day, []Story{story("s1"), story("s2")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || store.saves != 2 {
		t.Fatalf("write-ups = %d, saves = %d, want 2 and 2", len(got), store.saves)
	}
	if lede := got["s1"].Lede(); lede != "What happened to s1 first." {
		t.Fatalf("lede = %q", lede)
	}
	in := model.inputs[0]
	if len(in.Articles) != 2 || in.Articles[1].Ref != "A2" || in.Articles[1].Source != "NYT" || in.Articles[1].Content != "Content of "+in.Articles[1].Title {
		t.Fatalf("input articles = %+v", in.Articles)
	}
	if len(in.Images) != 2 || in.Images[1].Ref != "I2" || in.Images[1].ArticleRef != "A2" {
		t.Fatalf("input images = %+v", in.Images)
	}
}

func TestBuildNeverRewritesAWriteUpOfTheSameDate(t *testing.T) {
	store, model := newMemoryStore(), &citingModel{}
	earlier := WriteUp{StoryID: "s1", Summary: [][]Claim{{{Text: "Written first.", Cites: []string{"s1-a"}}}}}
	store.SaveWriteUp(context.Background(), day, earlier)
	got, err := NewBuilder(model, stubReader{}, store, Config{}).Build(context.Background(), day, []Story{story("s1"), story("s2")})
	if err != nil {
		t.Fatal(err)
	}
	if len(model.inputs) != 1 || model.inputs[0].Articles[0].ArticleID != "s2-a" {
		t.Fatalf("model calls = %d, want only s2's", len(model.inputs))
	}
	if got["s1"].Lede() != "Written first." {
		t.Fatalf("s1 = %+v, want the Write-up already saved for the date", got["s1"])
	}
}

func TestBuildLeavesOutAStoryWhoseWriteUpFailed(t *testing.T) {
	store, model := newMemoryStore(), &citingModel{fail: map[string]bool{"s1-a": true}}
	got, err := NewBuilder(model, stubReader{}, store, Config{}).Build(context.Background(), day, []Story{story("s1"), story("s2")})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["s1"]; ok || got["s2"].Lede() == "" {
		t.Fatalf("got = %+v, want s2 only", got)
	}
}

func TestBuildRunsAtMostConcurrencyCallsAtOnce(t *testing.T) {
	model := &citingModel{wait: 20 * time.Millisecond}
	stories := []Story{story("s1"), story("s2"), story("s3"), story("s4"), story("s5")}
	got, _ := NewBuilder(model, stubReader{}, newMemoryStore(), Config{Concurrency: 2}).Build(context.Background(), day, stories)
	if len(got) != 5 || model.maxSeen > 2 {
		t.Fatalf("write-ups = %d, max in flight = %d, want 5 and at most 2", len(got), model.maxSeen)
	}
}

func TestBuildStopsStartingWriteUpsOnceTheBudgetIsSpent(t *testing.T) {
	model := &citingModel{block: true}
	start := time.Now()
	got, err := NewBuilder(model, stubReader{}, newMemoryStore(), Config{Concurrency: 1, Budget: 30 * time.Millisecond}).
		Build(context.Background(), day, []Story{story("s1"), story("s2"), story("s3")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 || len(model.inputs) != 1 || time.Since(start) > time.Second {
		t.Fatalf("write-ups = %d, calls = %d, took %s; want none, one call, prompt return", len(got), len(model.inputs), time.Since(start))
	}
}
