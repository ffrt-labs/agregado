package digestartifact

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// covered is a Story reported by coverage Outlets, each Article scored score
// and Skipped as given.
func covered(id string, coverage, score int, tag string, skipped bool) StoryCluster {
	c := StoryCluster{ID: id}
	for i := 0; i < coverage; i++ {
		c.Members = append(c.Members, stories.Member{
			ArticleID: fmt.Sprintf("%s-%d", id, i), SourceID: fmt.Sprint(i + 1), SourceType: sources.Outlet,
			Title: id + " headline", CanonicalURL: fmt.Sprintf("https://outlet%d.example/%s", i, id),
			Score: score, Tags: []string{tag}, Skipped: skipped,
		})
	}
	return c
}

// members are a cluster's Articles as the Pool lists them.
func members(clusters ...StoryCluster) []Article {
	var out []Article
	for _, c := range clusters {
		for _, m := range c.Members {
			out = append(out, Article{ID: m.ArticleID, CanonicalURL: m.CanonicalURL, Title: m.Title, Score: m.Score, Source: m.SourceID, Topics: m.Tags})
		}
	}
	return out
}

var digestDay = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)

func sectionIDs(items []Item) (headlines, forYou []string) {
	for _, item := range items {
		if item.Section == SectionHeadlines {
			headlines = append(headlines, item.ID)
		} else {
			forYou = append(forYou, item.ID)
		}
	}
	return headlines, forYou
}

func TestTheDigestPutsWidelyCoveredStoriesInHeadlinesAndTheRestInForYou(t *testing.T) {
	summit := covered("summit", 4, 2, "politics", false)
	match := covered("match", 3, 5, "sports", true)
	niche := covered("niche", 2, 4, "tech", false)
	voice := Article{ID: "essay", CanonicalURL: "https://blog.example/essay", Title: "Essay", Score: 4, Source: "99", Topics: []string{"tech"}}
	store := &memoryStore{
		articles: append(members(summit, match, niche), voice),
		stories:  []StoryCluster{summit, match, niche}, artifacts: map[string]Artifact{},
	}
	frontier := &recordingFrontier{}
	artifact, _, err := NewService(store, frontier, "https://agregado.example", 3, 10).ForDate(context.Background(), digestDay)
	if err != nil {
		t.Fatal(err)
	}

	headlines, forYou := sectionIDs(artifact.Items)
	if want := []string{"summit"}; !reflect.DeepEqual(headlines, want) {
		t.Fatalf("Headlines = %v, want %v (the Skipped Story stays out)", headlines, want)
	}
	for _, c := range frontier.got {
		if c.ID == "summit" {
			t.Fatal("the frontier was offered a Headline for For you")
		}
	}
	seen := map[string]bool{}
	for _, id := range append(headlines, forYou...) {
		if seen[id] {
			t.Fatalf("%s is in both sections: Headlines %v, For you %v", id, headlines, forYou)
		}
		seen[id] = true
	}
	if !seen["essay"] || !seen["niche"] {
		t.Errorf("For you = %v, want the Voice's Article and the narrow Story", forYou)
	}
	if artifact.Items[0].ID != "summit" || artifact.SelectedCount != len(artifact.Items) {
		t.Errorf("items = %v, selected %d; want Headlines first and every item counted", append(headlines, forYou...), artifact.SelectedCount)
	}
	if got := artifact.Items[0].ReadURL; got != "https://agregado.example/e/2026-12-09/s/summit" {
		t.Errorf("Headline links to %s, want its Story page", got)
	}
}

func TestAHeadlineThatAlsoQualifiesForForYouIsMarkedAsMatchingYourInterests(t *testing.T) {
	liked := covered("liked", 3, 4, "science", false)
	other := covered("other", 3, 2, "world", false)
	store := &memoryStore{articles: members(liked, other), stories: []StoryCluster{liked, other}, artifacts: map[string]Artifact{}}
	artifact, _, err := NewService(store, &recordingFrontier{}, "https://agregado.example", 3, 10).ForDate(context.Background(), digestDay)
	if err != nil {
		t.Fatal(err)
	}
	marks := map[string]bool{}
	for _, item := range artifact.Items {
		if item.Section != SectionHeadlines {
			t.Fatalf("%s is in %q, want Headlines", item.ID, item.Section)
		}
		marks[item.ID] = item.MatchesInterests
	}
	if !marks["liked"] || marks["other"] {
		t.Fatalf("matches interests = %v, want liked (Score 4 ≥ floor 3) only", marks)
	}
}

func TestADigestWithOnlyHeadlinesIsNotEmpty(t *testing.T) {
	summit := covered("summit", 3, 1, "politics", false)
	store := &memoryStore{articles: members(summit), stories: []StoryCluster{summit}, artifacts: map[string]Artifact{}}
	frontier := &fakeFrontier{}
	artifact, created, err := NewService(store, frontier, "https://agregado.example", 3, 10).ForDate(context.Background(), digestDay)
	if err != nil {
		t.Fatal(err)
	}
	if !created || artifact.EmptyReason != "" || artifact.SelectedCount != 1 || frontier.calls != 0 {
		t.Fatalf("created %v, empty %q, selected %d, frontier calls %d; want a saved one-Headline Digest and no select call",
			created, artifact.EmptyReason, artifact.SelectedCount, frontier.calls)
	}
}

// The Stories and Headlines counts on each Digest trace are the before/after
// numbers for adding Outlets (#255).
func TestTheDigestTraceCountsStoriesAndHeadlines(t *testing.T) {
	summit, niche := covered("summit", 3, 2, "politics", false), covered("niche", 2, 4, "tech", false)
	store := &memoryStore{articles: members(summit, niche), stories: []StoryCluster{summit, niche}, artifacts: map[string]Artifact{}}
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	if _, _, err := NewService(store, &recordingFrontier{}, "https://x", 3, 10, WithTracerProvider(tp)).ForDate(context.Background(), digestDay); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, kv := range spans.GetSpans()[0].Attributes {
		got[string(kv.Key)] = kv.Value.Emit()
	}
	if got["langfuse.trace.metadata.story_count"] != "2" || got["langfuse.trace.metadata.headline_count"] != "1" {
		t.Fatalf("story_count %q, headline_count %q; want 2 and 1",
			got["langfuse.trace.metadata.story_count"], got["langfuse.trace.metadata.headline_count"])
	}
}

func TestHeadlineSettingsComeFromThePool(t *testing.T) {
	a, b := covered("a", 3, 3, "politics", false), covered("b", 3, 3, "politics", false)
	store := &memoryStore{articles: members(a, b), stories: []StoryCluster{a, b}, artifacts: map[string]Artifact{},
		headlines: HeadlineRules{MinCoverage: 3, Size: 5, PerTag: 1}}
	artifact, _, err := NewService(store, &recordingFrontier{}, "https://agregado.example", 3, 10).ForDate(context.Background(), digestDay)
	if err != nil {
		t.Fatal(err)
	}
	if headlines, _ := sectionIDs(artifact.Items); !reflect.DeepEqual(headlines, []string{"a"}) {
		t.Fatalf("Headlines = %v, want one politics Story at a cap of 1", headlines)
	}
}

func TestAnOldSelectionReadsAsForYou(t *testing.T) {
	old := `[{"ID":"a","CanonicalURL":"https://a","Title":"A","Score":4,"Topics":["tech"],"Exploration":false,"ReadURL":"r","UpvoteURL":"u","DownvoteURL":"d"}]`
	var items []Item
	if err := json.Unmarshal([]byte(old), &items); err != nil {
		t.Fatal(err)
	}
	if items[0].Section != "" || items[0].InHeadlines() || items[0].MatchesInterests {
		t.Fatalf("old item = %+v, want For you", items[0])
	}
	data, _ := json.Marshal(Item{Candidate: Candidate{Article: Article{ID: "s", Kind: KindStory}}, Section: SectionHeadlines, MatchesInterests: true})
	if !strings.Contains(string(data), `"Section":"headlines"`) || !strings.Contains(string(data), `"MatchesInterests":true`) {
		t.Fatalf("a Headline item is persisted as %s", data)
	}
}

func story(id string, coverage, score int, tag string, skipped bool) Article {
	return Article{ID: id, Kind: KindStory, Coverage: coverage, Score: score, Topics: []string{tag}, Skipped: skipped}
}

func ids(articles []Article) []string {
	out := []string{}
	for _, a := range articles {
		out = append(out, a.ID)
	}
	return out
}

func TestAWidelyCoveredSkippedStoryNeverReachesHeadlines(t *testing.T) {
	got := Headlines([]Article{
		story("football", 9, 1, "sports", true),
		story("summit", 3, 2, "politics", false),
	}, DefaultHeadlineRules)
	if want := []string{"summit"}; !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("Headlines = %v, want %v", ids(got), want)
	}
}

func TestAWidelyCoveredStoryScoredOneButNotSkippedCanBeAHeadline(t *testing.T) {
	got := Headlines([]Article{story("election", 5, 1, "politics", false)}, DefaultHeadlineRules)
	if want := []string{"election"}; !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("Headlines = %v, want %v", ids(got), want)
	}
}

func TestNoTagFillsHeadlinesPastItsCap(t *testing.T) {
	got := Headlines([]Article{
		story("p1", 9, 3, "politics", false),
		story("p2", 8, 3, "politics", false),
		story("p3", 7, 3, "politics", false),
		story("e1", 3, 3, "economy", false),
	}, HeadlineRules{MinCoverage: 3, Size: 5, PerTag: 2})
	if want := []string{"p1", "p2", "e1"}; !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("Headlines = %v, want %v", ids(got), want)
	}
}

func TestHeadlinesAreTheMostCoveredUpToTheSizeWithoutPadding(t *testing.T) {
	candidates := []Article{
		story("low", 3, 5, "a", false),
		story("high", 6, 1, "b", false),
		story("tie-better-score", 4, 4, "c", false),
		story("tie", 4, 2, "d", false),
		story("below", 2, 5, "e", false),
		{ID: "article", Coverage: 0, Score: 5, Topics: []string{"f"}},
	}
	got := Headlines(candidates, HeadlineRules{MinCoverage: 3, Size: 3, PerTag: 2})
	if want := []string{"high", "tie-better-score", "tie"}; !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("Headlines = %v, want %v", ids(got), want)
	}
	// A quiet day: one Story qualifies, and nothing pads it.
	got = Headlines(candidates, HeadlineRules{MinCoverage: 5, Size: 5, PerTag: 2})
	if want := []string{"high"}; !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("quiet day Headlines = %v, want %v", ids(got), want)
	}
}

func TestZeroHeadlineRulesTakeTheDefaults(t *testing.T) {
	if got := (HeadlineRules{}).OrDefaults(); got != DefaultHeadlineRules {
		t.Fatalf("OrDefaults = %+v, want %+v", got, DefaultHeadlineRules)
	}
	if DefaultHeadlineRules != (HeadlineRules{MinCoverage: 3, Size: 5, PerTag: 2}) {
		t.Fatalf("defaults = %+v, want Coverage 3, size 5, 2 per tag", DefaultHeadlineRules)
	}
}
