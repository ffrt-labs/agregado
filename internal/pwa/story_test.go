package pwa

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/telemetry"
)

const storyID = "9a1b2c3d-0a4d-4c8e-9a51-2b7f0e6d9c10"

type fakeStories struct {
	stories map[string]Story
	opened  map[string]bool
	votes   map[string]string
	// firstVoted is when each Story was first voted on.
	firstVoted map[string]time.Time
}

func newFakeStories() *fakeStories {
	return &fakeStories{stories: map[string]Story{storyID: {ID: storyID, Members: []stories.Member{
		{ArticleID: "a1", SourceID: "1", SourceTitle: "Deutsche Welle", SourceType: sources.Outlet, Title: "Bundestag beschließt Heizungsgesetz", CanonicalURL: "https://www.dw.com/a", Score: 3, Tags: []string{"politics"}},
		{ArticleID: "a2", SourceID: "2", SourceTitle: "The New York Times", SourceType: sources.Outlet, Title: "German parliament passes heating law", CanonicalURL: "https://www.nytimes.com/b", Score: 4, Tags: []string{"politics"},
			Summary: `{"kind":"news","claims":["The Bundestag passed the law."],"entities":[]}`},
		{ArticleID: "a3", SourceID: "1", SourceTitle: "Deutsche Welle", SourceType: sources.Outlet, Title: "Was das Gesetz bedeutet", CanonicalURL: "https://www.dw.com/c", Score: 2, Tags: []string{"economy"}},
	}}}, opened: map[string]bool{}, votes: map[string]string{}, firstVoted: map[string]time.Time{}}
}

func (f *fakeStories) Story(_ context.Context, id string) (Story, error) {
	s, ok := f.stories[id]
	if !ok {
		return Story{}, preferenceexport.ErrNotFound
	}
	s.Vote = f.votes[id]
	return s, nil
}
func (f *fakeStories) OpenStory(_ context.Context, id string) error {
	f.opened[id] = true
	return nil
}
func (f *fakeStories) VoteStory(_ context.Context, id string, vote Vote) (time.Time, error) {
	if _, ok := f.stories[id]; !ok {
		return time.Time{}, preferenceexport.ErrNotFound
	}
	f.votes[id] = string(vote)
	if _, ok := f.firstVoted[id]; !ok {
		f.firstVoted[id] = time.Date(2026, 12, 9, 8, len(f.firstVoted), 0, 0, time.UTC)
	}
	return f.firstVoted[id], nil
}

type fakeStorySettings struct {
	min       int
	headlines digestartifact.HeadlineRules
	weekend   time.Weekday
}

func (f *fakeStorySettings) MinCoverage(context.Context) (int, error) { return f.min, nil }
func (f *fakeStorySettings) SetMinCoverage(_ context.Context, n int) error {
	f.min = n
	return nil
}
func (f *fakeStorySettings) HeadlineRules(context.Context) (digestartifact.HeadlineRules, error) {
	return f.headlines.OrDefaults(), nil
}
func (f *fakeStorySettings) SetHeadlineRules(_ context.Context, rules digestartifact.HeadlineRules) error {
	f.headlines = rules
	return nil
}
func (f *fakeStorySettings) WeekendDay(context.Context) (time.Weekday, error) { return f.weekend, nil }
func (f *fakeStorySettings) SetWeekendDay(_ context.Context, day time.Weekday) error {
	f.weekend = day
	return nil
}

func TestTheStoryPageShowsHeadlineCoverageAndArticlesBySource(t *testing.T) {
	f := newFixture()
	w := f.serve(get("/stories/" + storyID))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	for _, want := range []string{
		"<h1>German parliament passes heating law</h1>",
		"Covered by 2 Sources", "politics", "The Bundestag passed the law.",
		"The New York Times", "Deutsche Welle",
		// Each Article links to its own page, which records an Open on it.
		`href="/articles/a1"`, `href="/articles/a2"`, `href="/articles/a3"`,
		`action="/stories/` + storyID + `/vote"`, `name="vote" value="up"`, `name="vote" value="down"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("Story page misses %q:\n%s", want, body)
		}
	}
	// Deutsche Welle's two Articles sit under one heading.
	if strings.Count(body, "Deutsche Welle") != 1 {
		t.Errorf("Deutsche Welle is listed %d times, want once with both Articles", strings.Count(body, "Deutsche Welle"))
	}
}

func TestViewingTheStoryPageRecordsTheStorysOpen(t *testing.T) {
	f := newFixture()
	f.serve(get("/stories/" + storyID))
	if !f.stories.opened[storyID] {
		t.Fatal("no Story Open recorded")
	}
	// A Story has no Langfuse trace, so no score is emitted for it.
	if len(f.scores.events) != 0 {
		t.Errorf("scores = %+v", f.scores.events)
	}
}

func TestAPrefetchedStoryPageIsNotAnOpen(t *testing.T) {
	f := newFixture()
	r := get("/stories/" + storyID)
	r.Header.Set(PrefetchHeader, "1")
	f.serve(r)
	if f.stories.opened[storyID] {
		t.Fatal("a prefetch recorded an Open")
	}
}

func TestVotingOnAStoryIsOneVoteNotOnePerArticle(t *testing.T) {
	f := newFixture()
	w := f.serve(post("/stories/"+storyID+"/vote", url.Values{"vote": {"up"}}))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/stories/"+storyID {
		t.Fatalf("status %d, location %q", w.Code, w.Header().Get("Location"))
	}
	if f.stories.votes[storyID] != "up" || len(f.votes) != 0 {
		t.Errorf("story votes %v, article votes %v; want the Story's only", f.stories.votes, f.votes)
	}
	if body := f.serve(get("/stories/" + storyID)).Body.String(); !strings.Contains(body, `class="chosen" name="vote" value="up"`) {
		t.Error("the Story page does not show the current Vote")
	}
}

// A Story's Vote reaches Langfuse as an Article's does, once per Story,
// on the Story's own trace key.
func TestAStoryVoteIsSentAsAUserVoteScore(t *testing.T) {
	f := newFixture()
	f.serve(post("/stories/"+storyID+"/vote", url.Values{"vote": {"up"}}))
	f.serve(get("/stories/" + storyID + "/vote/down"))
	if len(f.scores.events) != 2 {
		t.Fatalf("scores = %+v, want one per Vote", f.scores.events)
	}
	first, second := f.scores.events[0], f.scores.events[1]
	if first.Name != telemetry.UserVoteScore || first.TraceKey != telemetry.StoryKey(storyID) || first.StringValue != "up" || second.StringValue != "down" {
		t.Fatalf("scores = %+v", f.scores.events)
	}
	// The first Vote's time lets the second replace the first in Langfuse.
	if !first.Timestamp.Equal(second.Timestamp) {
		t.Fatalf("a changed Vote moved the score's time: %v then %v", first.Timestamp, second.Timestamp)
	}
}

func TestStorySettingsAreUnavailableWithoutAStore(t *testing.T) {
	f := newFixture()
	f.storySettings = nil
	for path, form := range map[string]url.Values{
		"/settings/stories":   {"min_coverage": {"3"}},
		"/settings/headlines": {"headlines_min_coverage": {"3"}, "headlines_size": {"5"}, "headlines_per_tag": {"2"}},
	} {
		if w := f.serve(post(path, form)); w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d, want 503", path, w.Code)
		}
	}
}

func TestTheEmailsStoryVoteLinkRecordsTheVoteAndShowsThePage(t *testing.T) {
	f := newFixture()
	w := f.serve(get("/stories/" + storyID + "/vote/down"))
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/stories/"+storyID) {
		t.Fatalf("status %d, location %q", w.Code, w.Header().Get("Location"))
	}
	if f.stories.votes[storyID] != "down" {
		t.Errorf("votes = %v", f.stories.votes)
	}
	// Landing on the page after voting is not an extra Open.
	f.serve(get(w.Header().Get("Location")))
	if f.stories.opened[storyID] {
		t.Error("the vote's redirect recorded an Open")
	}
	if w := f.serve(get("/stories/" + storyID + "/vote/sideways")); w.Code != http.StatusBadRequest {
		t.Errorf("a bad vote: status %d", w.Code)
	}
}

func TestAStoryThatDoesNotExistIsNotFound(t *testing.T) {
	f := newFixture()
	for _, path := range []string{"/stories/not-a-uuid", "/stories/00000000-0000-0000-0000-000000000000"} {
		if w := f.serve(get(path)); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", path, w.Code)
		}
	}
}

func TestTheEditionListsAStoryWithItsCoverage(t *testing.T) {
	f := newFixture()
	f.editions.found = true
	f.editions.artifact = digestartifact.Artifact{Date: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), SelectedCount: 1, CandidateCount: 3,
		Items: []digestartifact.Item{{Candidate: digestartifact.Candidate{Article: digestartifact.Article{
			ID: storyID, Kind: digestartifact.KindStory, Title: "German parliament passes heating law", Coverage: 2, Topics: []string{"politics"}, Score: 4}}}}}
	body := f.serve(get("/")).Body.String()
	if !strings.Contains(body, `href="/e/2026-12-09/s/`+storyID+`"`) || !strings.Contains(body, "Covered by 2 Sources") {
		t.Errorf("Edition misses the Story:\n%s", body)
	}
}

func TestSettingsExposeTheMinimumCoverageForAStory(t *testing.T) {
	f := newFixture()
	body := f.serve(get("/settings")).Body.String()
	if !strings.Contains(body, `name="min_coverage"`) || !strings.Contains(body, `value="2"`) {
		t.Fatalf("Settings miss the minimum Coverage (default 2):\n%s", body)
	}
	w := f.serve(post("/settings/stories", url.Values{"min_coverage": {"3"}}))
	if w.Code != http.StatusSeeOther || f.storySettings.min != 3 {
		t.Fatalf("status %d, min %d", w.Code, f.storySettings.min)
	}
	for _, bad := range []string{"1", "0", "x", "100"} {
		if w := f.serve(post("/settings/stories", url.Values{"min_coverage": {bad}})); w.Code != http.StatusBadRequest {
			t.Errorf("min_coverage %q: status %d", bad, w.Code)
		}
	}
}

func TestSettingsExposeTheHeadlinesRules(t *testing.T) {
	f := newFixture()
	body := f.serve(get("/settings")).Body.String()
	for _, want := range []string{
		`name="headlines_min_coverage" min="2" max="20" value="3"`,
		`name="headlines_size" min="1" max="10" value="5"`,
		`name="headlines_per_tag" min="1" max="10" value="2"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("Settings miss %s (the defaults):\n%s", want, body)
		}
	}
	if strings.Contains(body, "disabled") {
		t.Error("the Headlines settings are still disabled placeholders")
	}
	form := url.Values{"headlines_min_coverage": {"4"}, "headlines_size": {"3"}, "headlines_per_tag": {"1"}}
	w := f.serve(post("/settings/headlines", form))
	if want := (digestartifact.HeadlineRules{MinCoverage: 4, Size: 3, PerTag: 1}); w.Code != http.StatusSeeOther || f.storySettings.headlines != want {
		t.Fatalf("status %d, rules %+v, want 303 and %+v", w.Code, f.storySettings.headlines, want)
	}
	for field, bad := range map[string]string{"headlines_min_coverage": "1", "headlines_size": "0", "headlines_per_tag": "11"} {
		form := url.Values{"headlines_min_coverage": {"3"}, "headlines_size": {"5"}, "headlines_per_tag": {"2"}}
		form.Set(field, bad)
		if w := f.serve(post("/settings/headlines", form)); w.Code != http.StatusBadRequest {
			t.Errorf("%s %q: status %d, want 400", field, bad, w.Code)
		}
	}
}

func TestSettingsMoveTheWeekendBlock(t *testing.T) {
	f := newFixture()
	f.storySettings.weekend = time.Friday
	body := f.serve(get("/settings?tab=weekend")).Body.String()
	if !strings.Contains(body, `name="weekend_day"`) || !strings.Contains(body, `<option value="5" selected>Friday</option>`) {
		t.Fatalf("Settings miss the weekend block's day:\n%s", body)
	}
	if n := strings.Count(body[strings.Index(body, `name="weekend_day"`):], "<option"); n != 7 {
		t.Errorf("%d days to choose from, want 7", n)
	}
	w := f.serve(post("/settings/weekend", url.Values{"weekend_day": {"0"}}))
	if w.Code != http.StatusSeeOther || f.storySettings.weekend != time.Sunday || w.Header().Get("Location") != "/settings?tab=weekend&done=weekend" {
		t.Fatalf("status %d, day %s, to %s", w.Code, f.storySettings.weekend, w.Header().Get("Location"))
	}
	if body := f.serve(get("/settings?tab=weekend&done=weekend")).Body.String(); !strings.Contains(body, `<option value="0" selected>Sunday</option>`) || !strings.Contains(body, "Weekend block settings saved.") {
		t.Error("the saved day is not shown")
	}
	for _, bad := range []string{"", "7", "-1", "friday"} {
		if w := f.serve(post("/settings/weekend", url.Values{"weekend_day": {bad}})); w.Code != http.StatusBadRequest || f.storySettings.weekend != time.Sunday {
			t.Errorf("weekend_day %q: status %d, day %s", bad, w.Code, f.storySettings.weekend)
		}
	}
}

func TestARoundupItemLinkingToAStoryArticleIsListedAsAlsoCovered(t *testing.T) {
	f := newFixture()
	s := f.stories.stories[storyID]
	s.Members = append(s.Members,
		// Links to the NYT report already in the Story, tracking and all.
		stories.Member{ArticleID: "a4", SourceID: "9", SourceTitle: "TLDR", SourceType: sources.Roundup, Title: "Germany passes heating law",
			CanonicalURL: "https://bridge.example/p/tldr#2", LinksTo: "https://www.nytimes.com/b/?utm_source=tldr", Score: 4},
		// Links outside the Story: its reporting is its own.
		stories.Member{ArticleID: "a5", SourceID: "8", SourceTitle: "Hacker Newsletter", SourceType: sources.Roundup, Title: "Heating law explainer",
			CanonicalURL: "https://bridge.example/p/hn#5", LinksTo: "https://blog.example/heating", Score: 2},
	)
	f.stories.stories[storyID] = s

	body := f.serve(get("/stories/" + storyID)).Body.String()
	if !strings.Contains(body, "Covered by 4 Sources") {
		t.Errorf("the Roundup no longer adds Coverage:\n%s", body)
	}
	if strings.Contains(body, `href="/articles/a4"`) || strings.Contains(body, "Germany passes heating law") {
		t.Errorf("the NYT reporting is shown twice:\n%s", body)
	}
	if !strings.Contains(body, "Also covered by TLDR") {
		t.Errorf("TLDR is not listed as also covered:\n%s", body)
	}
	if !strings.Contains(body, `href="/articles/a5"`) || !strings.Contains(body, "<h2>Hacker Newsletter</h2>") {
		t.Errorf("an item linking elsewhere lost its own entry:\n%s", body)
	}
}
