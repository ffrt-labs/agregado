package search

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/stories"
)

type fakeEmbedder struct {
	calls []string
	model string
	err   error
}

func (f *fakeEmbedder) Embed(_ context.Context, text string) (stories.Vector, error) {
	f.calls = append(f.calls, text)
	if f.err != nil {
		return stories.Vector{}, f.err
	}
	return stories.Vector{Model: f.model, Values: []float32{1, 0}}, nil
}

type fakeStore struct {
	semantic, keyword []Hit
	semanticModel     string
	keywordQuery      string
}

func (f *fakeStore) Semantic(_ context.Context, v stories.Vector, limit int) ([]Hit, error) {
	f.semanticModel = v.Model
	return first(f.semantic, limit), nil
}

func (f *fakeStore) Keyword(_ context.Context, q string, limit int) ([]Hit, error) {
	f.keywordQuery = q
	return first(f.keyword, limit), nil
}

func first(h []Hit, n int) []Hit {
	if len(h) > n {
		return h[:n]
	}
	return h
}

var day = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

func story(id string) Hit   { return Hit{Kind: KindStory, ID: id, Date: day, Title: "Story " + id} }
func article(id string) Hit { return Hit{Kind: KindArticle, ID: id, Date: day, Title: "Article " + id} }

func ids(hits []Hit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.ID)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAnEmptyQueryFindsNothingAndCallsNoModel(t *testing.T) {
	embedder, store := &fakeEmbedder{model: "cf:bge"}, &fakeStore{semantic: []Hit{story("s1")}}
	got, err := NewService(store, embedder, Config{}).Search(context.Background(), "   ")
	if err != nil || len(got.Hits) != 0 || len(embedder.calls) != 0 {
		t.Fatalf("got %+v, %v; embed calls %v", got, err, embedder.calls)
	}
}

func TestAQueryIsEmbeddedOnceAndComparedOnlyWithVectorsOfThatModel(t *testing.T) {
	embedder, store := &fakeEmbedder{model: "cf:bge"}, &fakeStore{semantic: []Hit{story("s1")}}
	got, err := NewService(store, embedder, Config{}).Search(context.Background(), " the strike at the port ")
	if err != nil {
		t.Fatal(err)
	}
	if len(embedder.calls) != 1 || embedder.calls[0] != "the strike at the port" {
		t.Fatalf("embed calls %q", embedder.calls)
	}
	if store.semanticModel != "cf:bge" || store.keywordQuery != "the strike at the port" {
		t.Fatalf("semantic model %q, keyword query %q", store.semanticModel, store.keywordQuery)
	}
	if !got.Semantic || !equal(ids(got.Hits), []string{"s1"}) {
		t.Fatalf("got %+v", got)
	}
}

func TestHitsFoundBothWaysRankFirstAndAppearOnce(t *testing.T) {
	store := &fakeStore{
		semantic: []Hit{story("a"), story("both"), article("c")},
		keyword:  []Hit{article("d"), story("both")},
	}
	got, _ := NewService(store, &fakeEmbedder{model: "m"}, Config{}).Search(context.Background(), "q")
	if want := []string{"both", "a", "d", "c"}; !equal(ids(got.Hits), want) {
		t.Fatalf("got %v, want %v", ids(got.Hits), want)
	}
}

func TestAStoryAndAnArticleWithTheSameIDAreDifferentHits(t *testing.T) {
	store := &fakeStore{semantic: []Hit{story("x")}, keyword: []Hit{article("x")}}
	got, _ := NewService(store, &fakeEmbedder{model: "m"}, Config{}).Search(context.Background(), "q")
	if len(got.Hits) != 2 {
		t.Fatalf("got %+v", got.Hits)
	}
}

func TestWhenTheQueryCannotBeEmbeddedSearchIsKeywordOnly(t *testing.T) {
	store := &fakeStore{semantic: []Hit{story("s")}, keyword: []Hit{article("k")}}
	got, err := NewService(store, &fakeEmbedder{err: errors.New("4006: out of neurons")}, Config{}).Search(context.Background(), "q")
	if err != nil || got.Semantic || !equal(ids(got.Hits), []string{"k"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	got, err = NewService(store, nil, Config{}).Search(context.Background(), "q")
	if err != nil || got.Semantic || !equal(ids(got.Hits), []string{"k"}) {
		t.Fatalf("no embedder: got %+v, %v", got, err)
	}
}

func TestResultsAreCappedAtTheLimit(t *testing.T) {
	var many []Hit
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		many = append(many, story(id))
	}
	got, _ := NewService(&fakeStore{semantic: many}, &fakeEmbedder{model: "m"}, Config{Limit: 3}).Search(context.Background(), "q")
	if len(got.Hits) != 3 {
		t.Fatalf("got %d hits", len(got.Hits))
	}
}

func TestALongQueryIsCut(t *testing.T) {
	embedder := &fakeEmbedder{model: "m"}
	long := make([]rune, MaxQueryRunes+50)
	for i := range long {
		long[i] = 'é'
	}
	NewService(&fakeStore{}, embedder, Config{}).Search(context.Background(), string(long))
	if n := len([]rune(embedder.calls[0])); n != MaxQueryRunes {
		t.Fatalf("embedded %d runes", n)
	}
}

func TestAHitLinksToItsEditionPage(t *testing.T) {
	if got := story("s1").Href(); got != "/e/2026-12-02/s/s1" {
		t.Fatalf("Story href %q", got)
	}
	// #258: an Article links to the Edition it appeared in, at its item.
	if got := article("a1").Href(); got != "/e/2026-12-02#item-a1" {
		t.Fatalf("Article href %q", got)
	}
	if got := (Hit{Kind: KindArticle, ID: "a1"}).Href(); got != "/articles/a1" {
		t.Fatalf("Article in no Edition: href %q", got)
	}
}
