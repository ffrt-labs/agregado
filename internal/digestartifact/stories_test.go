package digestartifact

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// heatingLaw is one event reported by two Outlets (one twice) and a Roundup.
func heatingLaw() StoryCluster {
	return StoryCluster{ID: "story-1", Members: []stories.Member{
		{ArticleID: "dw-1", SourceID: "1", SourceTitle: "DW", SourceType: sources.Outlet, Title: "Bundestag beschließt Heizungsgesetz", CanonicalURL: "https://dw.com/1", Score: 3, Tags: []string{"politics"}, Summary: `{"kind":"news","claims":["Der Bundestag hat das Gesetz beschlossen."],"entities":[]}`},
		{ArticleID: "nyt-1", SourceID: "2", SourceTitle: "NYT", SourceType: sources.Outlet, Title: "German parliament passes heating law", CanonicalURL: "https://nyt.com/1", Score: 4, Tags: []string{"politics"}},
		{ArticleID: "dw-2", SourceID: "1", SourceTitle: "DW", SourceType: sources.Outlet, Title: "Was das Heizungsgesetz bedeutet", CanonicalURL: "https://dw.com/2", Score: 2, Tags: []string{"economy"}},
	}}
}

func storyPool() []Article {
	return []Article{
		{ID: "dw-1", CanonicalURL: "https://dw.com/1", Title: "Bundestag beschließt Heizungsgesetz", Score: 3, Source: "1"},
		{ID: "nyt-1", CanonicalURL: "https://nyt.com/1", Title: "German parliament passes heating law", Score: 4, Source: "2"},
		{ID: "dw-2", CanonicalURL: "https://dw.com/2", Title: "Was das Heizungsgesetz bedeutet", Score: 2, Source: "1"},
		{ID: "blog-1", CanonicalURL: "https://blog/1", Title: "A Voice's essay", Score: 4, Source: "9"},
	}
}

// recordingFrontier keeps the candidates it was given and chooses them all.
type recordingFrontier struct{ got []Candidate }

func (f *recordingFrontier) Select(_ context.Context, candidates []Candidate) ([]Choice, error) {
	f.got = candidates
	choices := make([]Choice, len(candidates))
	for i, c := range candidates {
		choices[i] = Choice{ArticleID: c.ID}
	}
	return choices, nil
}

func TestForYouTakesAStoryInPlaceOfItsArticles(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []StoryCluster{heatingLaw()}, artifacts: map[string]Artifact{}}
	frontier := &recordingFrontier{}
	artifact, _, err := NewService(store, frontier, "https://agregado.example", 3, 10).ForDate(context.Background(), time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range frontier.got {
		ids = append(ids, c.ID)
	}
	if !reflect.DeepEqual(ids, []string{"story-1", "blog-1"}) {
		t.Fatalf("candidates = %v, want the Story and the Voice's Article, no member Articles", ids)
	}
	story := artifact.Items[0]
	if story.Kind != KindStory || story.Coverage != 2 || story.Score != 4 || !reflect.DeepEqual(story.Topics, []string{"politics"}) {
		t.Errorf("story item = %+v", story.Article)
	}
	if story.Title != "German parliament passes heating law" || !reflect.DeepEqual(story.Sources, []string{"NYT", "DW"}) {
		t.Errorf("story headline/sources = %q %v", story.Title, story.Sources)
	}
	if story.ReadURL != "https://agregado.example/e/2026-12-09/s/story-1" ||
		story.UpvoteURL != "https://agregado.example/e/2026-12-09/s/story-1/vote/up" ||
		story.DownvoteURL != "https://agregado.example/e/2026-12-09/s/story-1/vote/down" {
		t.Errorf("story links = %s %s %s", story.ReadURL, story.UpvoteURL, story.DownvoteURL)
	}
}

func TestAClusterBelowTheMinimumCoverageStaysPlainArticles(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []StoryCluster{heatingLaw()}, minCoverage: 3, artifacts: map[string]Artifact{}}
	frontier := &recordingFrontier{}
	if _, _, err := NewService(store, frontier, "https://agregado.example", 1, 10).ForDate(context.Background(), time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	for _, c := range frontier.got {
		if c.Kind == KindStory {
			t.Fatalf("a Coverage-2 cluster became a Story at min Coverage 3: %+v", c)
		}
	}
	if len(frontier.got) != 4 {
		t.Errorf("candidates = %d, want the 4 plain Articles", len(frontier.got))
	}
}

func TestStoriesDoNotPenaliseEachOtherForDiversity(t *testing.T) {
	other := StoryCluster{ID: "story-2", Members: []stories.Member{
		{ArticleID: "x", SourceID: "1", SourceType: sources.Outlet, Score: 4, Tags: []string{"world"}},
		{ArticleID: "y", SourceID: "2", SourceType: sources.Outlet, Score: 4, Tags: []string{"world"}},
	}}
	got := storyCandidates([]StoryCluster{heatingLaw(), other}, 2)
	if len(got) != 2 || got[0].Source == got[1].Source {
		t.Errorf("story candidates = %+v; want distinct diversity keys", got)
	}
}

func TestAStoryIsNotScoredOnAnArticleTrace(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []StoryCluster{heatingLaw()}, artifacts: map[string]Artifact{}}
	sink := &fakeScoreSink{}
	if _, _, err := NewService(store, &recordingFrontier{}, "https://agregado.example", 3, 10, WithScoreSink(sink)).ForDate(context.Background(), time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	for _, e := range sink.events {
		if strings.Contains(e.TraceKey, "story-1") {
			t.Errorf("a Story was scored on %s", e.TraceKey)
		}
	}
}

func TestTheEmailShowsAStorysCoverageAndTag(t *testing.T) {
	story := Article{ID: "story-1", Kind: KindStory, Title: "German parliament passes heating law", CanonicalURL: "",
		Score: 4, Topics: []string{"politics"}, Coverage: 3, Sources: []string{"NYT", "DW", "TLDR"}}
	h, text := Render(Artifact{
		Date: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), CandidateCount: 5, SelectedCount: 1,
		Items: []Item{{Candidate: Candidate{Article: story}, ReadURL: "https://x/stories/story-1", UpvoteURL: "https://x/stories/story-1/vote/up", DownvoteURL: "https://x/stories/story-1/vote/down"}},
	})
	for name, out := range map[string]string{"html": visible(h), "text": text} {
		if !strings.Contains(out, "Covered by 3 Sources · politics") {
			t.Errorf("%s lacks the Coverage line:\n%s", name, out)
		}
	}
	if !strings.Contains(h, `href="https://x/stories/story-1"`) || !strings.Contains(text, "https://x/stories/story-1") {
		t.Error("the Story item does not link to its Story page")
	}
	// An Article item is unchanged: no Coverage line.
	h, _ = renderedItem(Article{ID: "a", CanonicalURL: "https://a.example/x", Title: "A", Score: 4, Topics: []string{"tech"}}, false)
	if strings.Contains(visible(h), "Covered by") {
		t.Error("an Article item shows a Coverage line")
	}
}

func TestAnOldSelectionStillReadsAsArticles(t *testing.T) {
	// digest_artifacts.selection rows written before Stories.
	old := `[{"ID":"a","CanonicalURL":"https://a","Title":"A","Summary":"","Source":"","Author":"","Score":4,"Topics":["tech"],"Exploration":false,"ReadURL":"r","UpvoteURL":"u","DownvoteURL":"d"}]`
	var items []Item
	if err := json.Unmarshal([]byte(old), &items); err != nil {
		t.Fatal(err)
	}
	if items[0].Kind != "" || items[0].Coverage != 0 || items[0].ID != "a" {
		t.Errorf("item = %+v", items[0])
	}
	data, _ := json.Marshal(items[0])
	if strings.Contains(string(data), "Kind") || strings.Contains(string(data), "Coverage") {
		t.Errorf("an Article item gained Story fields: %s", data)
	}
}
