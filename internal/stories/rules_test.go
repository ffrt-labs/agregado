package stories

import (
	"testing"

	"github.com/felipeafreitas/agregado/internal/sources"
)

func member(id, source string, typ sources.Type, score int, tag string) Member {
	return Member{ArticleID: id, SourceID: source, SourceType: typ, Title: "title " + id, Score: score, Tags: []string{tag}}
}

func TestTwoArticlesFromOneSourceCountAsCoverageOne(t *testing.T) {
	members := []Member{
		member("a", "12", sources.Outlet, 3, "world"),
		member("b", "12", sources.Outlet, 4, "world"),
	}
	if got := Coverage(members); got != 1 {
		t.Errorf("Coverage = %d, want 1", got)
	}
	if IsStory(members, DefaultMinCoverage) {
		t.Error("two Articles of one Source made a Story")
	}
}

func TestCoverageCountsDistinctOutletsAndRoundups(t *testing.T) {
	members := []Member{
		member("a", "12", sources.Outlet, 3, "world"),
		member("b", "12", sources.Outlet, 4, "world"),
		member("c", "40", sources.Roundup, 2, "world"),
		// Retyped to a Voice after it joined: no longer evidence of reach.
		member("d", "77", sources.Voice, 5, "world"),
	}
	if got := Coverage(members); got != 2 {
		t.Errorf("Coverage = %d, want 2", got)
	}
	if !IsStory(members, 2) {
		t.Error("an Outlet and a Roundup did not make a Story at min Coverage 2")
	}
	if IsStory(members, 3) {
		t.Error("Coverage 2 made a Story at min Coverage 3")
	}
}

func skippedMember(id, source string, skipped bool) Member {
	m := member(id, source, sources.Outlet, 1, "sports")
	m.Skipped = skipped
	return m
}

func TestAStoryIsSkippedWhenMostOfItsArticlesAre(t *testing.T) {
	for _, tc := range []struct {
		name    string
		members []Member
		want    bool
	}{
		{"two of three", []Member{skippedMember("a", "1", true), skippedMember("b", "2", true), skippedMember("c", "3", false)}, true},
		{"all", []Member{skippedMember("a", "1", true), skippedMember("b", "2", true)}, true},
		{"half is not most", []Member{skippedMember("a", "1", true), skippedMember("b", "2", false)}, false},
		{"one of three", []Member{skippedMember("a", "1", true), skippedMember("b", "2", false), skippedMember("c", "3", false)}, false},
		{"none", nil, false},
	} {
		if got := Skipped(tc.members); got != tc.want {
			t.Errorf("%s: Skipped = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAStoryNeedsAtLeastTwoSourcesWhateverTheSetting(t *testing.T) {
	members := []Member{member("a", "12", sources.Outlet, 3, "world")}
	for _, min := range []int{0, 1} {
		if IsStory(members, min) {
			t.Errorf("one Source made a Story at min Coverage %d", min)
		}
	}
}

func TestTagIsTheMostCommonAmongTheArticles(t *testing.T) {
	members := []Member{
		member("a", "1", sources.Outlet, 5, "technology"),
		member("b", "2", sources.Outlet, 2, "economy"),
		member("c", "3", sources.Roundup, 2, "economy"),
	}
	if got := Tag(members); got != "economy" {
		t.Errorf("Tag = %q, want economy", got)
	}
}

func TestATiedTagGoesToTheHeadlineArticle(t *testing.T) {
	members := []Member{
		member("a", "1", sources.Outlet, 2, "economy"),
		member("b", "2", sources.Outlet, 5, "technology"),
	}
	if got := Tag(members); got != "technology" {
		t.Errorf("Tag = %q, want technology (the highest-scored Article's)", got)
	}
}

func TestScoreIsTheHighestArticleScore(t *testing.T) {
	members := []Member{
		member("a", "1", sources.Outlet, 2, "x"),
		member("b", "2", sources.Outlet, 4, "x"),
		member("c", "3", sources.Roundup, 3, "x"),
	}
	if got := Score(members); got != 4 {
		t.Errorf("Score = %d, want 4", got)
	}
}

func TestHeadlinePrefersTheHighestScoreThenAnOutlet(t *testing.T) {
	members := []Member{
		member("roundup", "3", sources.Roundup, 4, "x"),
		member("outlet", "1", sources.Outlet, 4, "x"),
		member("low", "2", sources.Outlet, 2, "x"),
	}
	if got := Headline(members).ArticleID; got != "outlet" {
		t.Errorf("Headline = %q, want the Outlet among the top Scores", got)
	}
}

func TestTheHeadlineIsNeverARoundupItemEchoingAReport(t *testing.T) {
	outlet := member("outlet", "1", sources.Outlet, 3, "x")
	outlet.CanonicalURL = "https://www.nytimes.com/b"
	echo := member("item", "3", sources.Roundup, 5, "x")
	echo.CanonicalURL, echo.LinksTo = "https://bridge.example/p/tldr#2", "https://www.nytimes.com/b"
	if got := Headline([]Member{echo, outlet}).ArticleID; got != "outlet" {
		t.Errorf("Headline = %q, want the report the item links to", got)
	}
}

func TestOnlyOutletsAndRoundupsJoinStories(t *testing.T) {
	for typ, want := range map[sources.Type]bool{sources.Outlet: true, sources.Roundup: true, sources.Voice: false, "": false} {
		if got := Joins(typ); got != want {
			t.Errorf("Joins(%q) = %v, want %v", typ, got, want)
		}
	}
}

func TestBySourceGroupsArticlesUnderTheirSource(t *testing.T) {
	members := []Member{
		{ArticleID: "a", SourceID: "1", SourceTitle: "DW"},
		{ArticleID: "b", SourceID: "2", SourceTitle: "NYT"},
		{ArticleID: "c", SourceID: "1", SourceTitle: "DW"},
	}
	groups := BySource(members)
	if len(groups) != 2 || groups[0].Title != "DW" || len(groups[0].Articles) != 2 || groups[1].Title != "NYT" {
		t.Errorf("groups = %+v", groups)
	}
}
