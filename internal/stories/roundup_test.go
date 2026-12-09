package stories

import (
	"context"
	"testing"

	"github.com/felipeafreitas/agregado/internal/sources"
)

// roundupStore is a memoryStore that also knows Articles by canonical URL
// and each Article's Source, so Coverage can be read off its Stories.
type roundupStore struct {
	*memoryStore
	byURL   map[string]Member
	members map[string]Member
	asked   [][]string
}

func newRoundupStore() *roundupStore {
	return &roundupStore{memoryStore: newMemoryStore(), byURL: map[string]Member{}, members: map[string]Member{}}
}

func (s *roundupStore) index(m Member) {
	s.byURL[m.CanonicalURL] = m
	s.members[m.ArticleID] = m
}

func (s *roundupStore) Linked(_ context.Context, articleID string, links []string) (Member, bool, error) {
	s.asked = append(s.asked, links)
	for _, l := range links {
		if m, ok := s.byURL[l]; ok && m.ArticleID != articleID && Joins(m.SourceType) {
			return m, true, nil
		}
	}
	return Member{}, false, nil
}

func (s *roundupStore) LinkingItems(_ context.Context, articleID string, urls []string) ([]Member, error) {
	var out []Member
	for _, m := range s.members {
		if m.ArticleID == articleID || m.SourceType != sources.Roundup || s.stories[m.ArticleID] != "" {
			continue
		}
		for _, u := range urls {
			if m.LinksTo == u {
				out = append(out, m)
				break
			}
		}
	}
	return out, nil
}

func (s *roundupStore) coverage(storyID string) int {
	var in []Member
	for id, story := range s.stories {
		if story == storyID {
			in = append(in, s.members[id])
		}
	}
	return Coverage(in)
}

// heatingLawStory is a Story of two Outlets' reports, nyt-1 and dw-1.
func heatingLawStory() *roundupStore {
	s := newRoundupStore()
	s.types["nyt"], s.types["dw"], s.types["tldr"] = sources.Outlet, sources.Outlet, sources.Roundup
	s.index(Member{ArticleID: "nyt-1", SourceID: "nyt", SourceType: sources.Outlet, CanonicalURL: "https://www.nytimes.com/2026/12/08/heating-law.html"})
	s.index(Member{ArticleID: "dw-1", SourceID: "dw", SourceType: sources.Outlet, CanonicalURL: "https://www.dw.com/de/heizungsgesetz/a-1"})
	s.stories["nyt-1"], s.stories["dw-1"] = "story-heating", "story-heating"
	return s
}

func item(id, link string) Article {
	return Article{ID: id, SourceID: "tldr", Title: "Germany passes its heating law", LinksTo: link}
}

func TestARoundupItemLinkingToAnOutletsArticleRaisesItsStorysCoverageByOne(t *testing.T) {
	store := heatingLawStory()
	judge := &fakeJudge{}
	svc := NewService(store, &fakeEmbedder{}, judge, Config{})
	before := store.coverage("story-heating")

	store.members["tldr-1#1"] = Member{ArticleID: "tldr-1#1", SourceID: "tldr", SourceType: sources.Roundup}
	storyID, err := svc.Assign(context.Background(), item("tldr-1#1", "https://www.nytimes.com/2026/12/08/heating-law.html"))
	if err != nil {
		t.Fatal(err)
	}
	if storyID != "story-heating" {
		t.Fatalf("story = %q, want the linked Article's", storyID)
	}
	if got := store.coverage("story-heating"); got != before+1 {
		t.Errorf("Coverage %d → %d, want +1", before, got)
	}
	// The link is the confirmation: no model call.
	if len(judge.pairs) != 0 {
		t.Errorf("judge called %d times for a linked item", len(judge.pairs))
	}
}

// The reverse of the join above: the item arrived first, when its link
// named no Article yet. Indexing the Outlet's Article it links to brings it
// into that Article's Story, again without a model call.
func TestAnOutletsArticleTakesInTheRoundupItemsAlreadyLinkingToIt(t *testing.T) {
	store := newRoundupStore()
	store.types["nyt"], store.types["tldr"] = sources.Outlet, sources.Roundup
	store.index(Member{ArticleID: "tldr-1#1", SourceID: "tldr", SourceType: sources.Roundup,
		LinksTo: "https://www.nytimes.com/2026/12/08/heating-law.html", CanonicalURL: "https://tldr.example/1#1"})
	store.members["nyt-1"] = Member{ArticleID: "nyt-1", SourceID: "nyt", SourceType: sources.Outlet}
	judge := &fakeJudge{}
	svc := NewService(store, &fakeEmbedder{}, judge, Config{})

	// The canonical URL arrives with tracking and a slash; the item's link has neither.
	storyID, err := svc.Assign(context.Background(), Article{ID: "nyt-1", SourceID: "nyt", Title: "German parliament passes heating law",
		CanonicalURL: "https://www.nytimes.com/2026/12/08/heating-law.html/?utm_source=rss"})
	if err != nil {
		t.Fatal(err)
	}
	if storyID == "" || store.stories["tldr-1#1"] != storyID {
		t.Fatalf("story %q, stories %v; want the item in the Outlet Article's Story", storyID, store.stories)
	}
	if got := store.coverage(storyID); got != 2 {
		t.Errorf("Coverage = %d, want 2", got)
	}
	if len(judge.pairs) != 0 {
		t.Errorf("judge called %d times for a linked item", len(judge.pairs))
	}
}

func TestTwoItemsOfOneIssueAboutOneEventCountOnce(t *testing.T) {
	store := heatingLawStory()
	svc := NewService(store, &fakeEmbedder{}, &fakeJudge{}, Config{})
	for _, it := range []Article{
		item("tldr-1#1", "https://www.nytimes.com/2026/12/08/heating-law.html"),
		item("tldr-1#4", "https://www.dw.com/de/heizungsgesetz/a-1"),
	} {
		store.members[it.ID] = Member{ArticleID: it.ID, SourceID: "tldr", SourceType: sources.Roundup}
		if _, err := svc.Assign(context.Background(), it); err != nil {
			t.Fatal(err)
		}
	}
	if store.stories["tldr-1#4"] != "story-heating" {
		t.Fatalf("stories = %v", store.stories)
	}
	if got := store.coverage("story-heating"); got != 3 {
		t.Errorf("Coverage = %d, want 3: the Roundup counts once", got)
	}
}

func TestAnItemsLinkIsMatchedWithoutItsTrackingAndSlash(t *testing.T) {
	store := heatingLawStory()
	store.index(Member{ArticleID: "pg-1", SourceID: "nyt", SourceType: sources.Outlet, CanonicalURL: "https://www.postgresql.org/about/news/19/"})
	svc := NewService(store, &fakeEmbedder{}, &fakeJudge{}, Config{})
	if _, err := svc.Assign(context.Background(), item("tldr-1#2", "https://www.postgresql.org/about/news/19")); err != nil {
		t.Fatal(err)
	}
	if store.stories["tldr-1#2"] == "" || store.stories["tldr-1#2"] != store.stories["pg-1"] {
		t.Errorf("stories = %v, want the item with the Article its link names", store.stories)
	}
}

func TestAnItemLinkingOutsideTheIndexIsMatchedLikeAnyArticle(t *testing.T) {
	store := heatingLawStory()
	store.candidates = []Candidate{candidate("dw-1", "dw", sources.Outlet, "Heizungsgesetz [heating-law]", 0.2)}
	judge := &fakeJudge{}
	svc := NewService(store, &fakeEmbedder{}, judge, Config{})
	a := item("tldr-1#1", "https://example.com/not-indexed")
	a.Title = "Germany passes its heating law [heating-law]"
	storyID, err := svc.Assign(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	if storyID != "story-heating" || len(judge.pairs) != 1 {
		t.Errorf("story %q, judge calls %d; want the neighbour confirmed by the model", storyID, len(judge.pairs))
	}
}

func TestAnArticleWithNoLinkAsksNothingOfTheIndex(t *testing.T) {
	store := heatingLawStory()
	svc := NewService(store, &fakeEmbedder{}, &fakeJudge{}, Config{})
	if _, err := svc.Assign(context.Background(), Article{ID: "nyt-2", SourceID: "nyt", Title: "x"}); err != nil {
		t.Fatal(err)
	}
	if len(store.asked) != 0 {
		t.Errorf("looked up links %v for an Article with none", store.asked)
	}
}
