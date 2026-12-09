package digestartifact

import (
	"reflect"
	"testing"
)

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
	if got := (HeadlineRules{}).orDefaults(); got != DefaultHeadlineRules {
		t.Fatalf("orDefaults = %+v, want %+v", got, DefaultHeadlineRules)
	}
	if DefaultHeadlineRules != (HeadlineRules{MinCoverage: 3, Size: 5, PerTag: 2}) {
		t.Fatalf("defaults = %+v, want Coverage 3, size 5, 2 per tag", DefaultHeadlineRules)
	}
}
