package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"testing"

	"github.com/felipeafreitas/agregado/internal/ai"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// vectorStore is an in-memory stories.Store that finds neighbours by cosine
// distance, as the pgvector query does.
type vectorStore struct {
	articles   map[string]stories.Article
	embeddings map[string]stories.Vector
	verdicts   map[[2]string]bool
	story      map[string]string
	next       int
}

func newVectorStore() *vectorStore {
	return &vectorStore{articles: map[string]stories.Article{}, embeddings: map[string]stories.Vector{}, verdicts: map[[2]string]bool{}, story: map[string]string{}}
}

func (s *vectorStore) SourceType(context.Context, string) (sources.Type, error) {
	return sources.Outlet, nil
}
func (s *vectorStore) SaveEmbedding(_ context.Context, id string, v stories.Vector) error {
	s.embeddings[id] = v
	return nil
}
func (s *vectorStore) Neighbours(_ context.Context, id string, v stories.Vector, q stories.NeighbourQuery) ([]stories.Candidate, error) {
	var out []stories.Candidate
	for other, w := range s.embeddings {
		if other == id || w.Model != v.Model {
			continue
		}
		if d := cosine(v.Values, w.Values); d <= q.MaxDistance {
			a := s.articles[other]
			out = append(out, stories.Candidate{Member: stories.Member{ArticleID: other, SourceID: a.SourceID, SourceType: sources.Outlet, Title: a.Title, Summary: a.Summary}, Distance: d})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Distance < out[j].Distance })
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}
func (s *vectorStore) Linked(context.Context, string, []string) (stories.Member, bool, error) {
	return stories.Member{}, false, nil
}
func (s *vectorStore) LinkingItems(context.Context, string, []string) ([]stories.Member, error) {
	return nil, nil
}
func (s *vectorStore) StoryOf(_ context.Context, id string) (string, []stories.Member, error) {
	story := s.story[id]
	if story == "" {
		return "", nil, nil
	}
	var members []stories.Member
	for other, in := range s.story {
		if in == story {
			a := s.articles[other]
			members = append(members, stories.Member{ArticleID: other, Title: a.Title, Summary: a.Summary})
		}
	}
	return story, members, nil
}
func (s *vectorStore) Verdict(_ context.Context, a, b string) (bool, bool, error) {
	v, ok := s.verdicts[[2]string{a, b}]
	return v, ok, nil
}
func (s *vectorStore) SaveVerdict(_ context.Context, a, b string, same bool) error {
	s.verdicts[[2]string{a, b}] = same
	return nil
}
func (s *vectorStore) Join(_ context.Context, id, neighbour string) (string, error) {
	if story, ok := s.story[neighbour]; ok {
		s.story[id] = story
		return story, nil
	}
	s.next++
	story := fmt.Sprintf("story-%d", s.next)
	s.story[id], s.story[neighbour] = story, story
	return story, nil
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	return 1 - dot/(math.Sqrt(na)*math.Sqrt(nb))
}

func TestTwoReportsOfOneEventFormOneStoryOnTheFake(t *testing.T) {
	router, err := ai.NewRouter(ai.RouterConfig{Chat: "fake:chat", Embedding: "fake:embed"})
	if err != nil {
		t.Fatal(err)
	}
	provider := ai.NewCloudflareProvider("", "", "", 0, 0, nil, ai.WithRouter(router))
	store := newVectorStore()
	service := stories.NewService(store, storyModel{provider}, storyModel{provider}, stories.Config{})
	ctx := context.Background()

	assign := func(id, source, title, content string) string {
		t.Helper()
		summary, err := provider.SummarizeArticle(ctx, title, content)
		if err != nil {
			t.Fatal(err)
		}
		a := stories.Article{ID: id, SourceID: source, Title: title, Summary: summary}
		store.articles[id] = a
		story, err := service.Assign(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		return story
	}

	const title, lead = "Bundestag passes the heating law", "Germany's parliament passed the heating law on Friday after months of debate."
	assign("dw-1", "dw", title, lead)
	story := assign("nyt-1", "nyt", title, lead)
	unrelated := assign("verge-1", "verge", "Apple ships a new iPhone with a better camera", "The phone goes on sale next week in forty countries.")

	if story == "" || store.story["dw-1"] != story {
		t.Errorf("stories = %v; want dw-1 and nyt-1 in one Story", store.story)
	}
	if unrelated != "" || store.story["verge-1"] != "" {
		t.Errorf("verge-1 is in Story %q; want an unrelated Article in none", store.story["verge-1"])
	}
}
