package digestartifact

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// fakeWriter writes a lede for every Story it is given and records the
// order. A Story in updates continues the earlier Story given.
type fakeWriter struct {
	calls   int
	got     []string
	fail    error
	updates map[string]Thread
}

func (w *fakeWriter) WriteUps(_ context.Context, _ time.Time, list []WindowStory) (map[string]Written, error) {
	w.calls++
	if w.fail != nil {
		return nil, w.fail
	}
	out := map[string]Written{}
	for _, s := range list {
		w.got = append(w.got, s.ID)
		written := Written{Lede: "Lede of " + s.ID + "."}
		if u, ok := w.updates[s.ID]; ok {
			written.UpdateTo = &u
		}
		out[s.ID] = written
	}
	return out, nil
}

func TestAContinuationIsMarkedInTheEmailWithALinkToThePreviousEdition(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []WindowStory{heatingLaw()}, artifacts: map[string]Artifact{}}
	writer := &fakeWriter{updates: map[string]Thread{"story-1": {StoryID: "story-0", Date: editionDay.AddDate(0, 0, -1)}}}
	artifact, _, err := NewService(store, &recordingFrontier{}, "https://agregado.example", 3, 10, WithWriter(writer)).
		ForDate(context.Background(), editionDay)
	if err != nil {
		t.Fatal(err)
	}
	story := artifact.Items[0]
	previous := "https://agregado.example/e/2026-12-08/s/story-0"
	if story.UpdateURL != previous {
		t.Fatalf("update url = %q, want the previous Story's Edition page", story.UpdateURL)
	}
	if !strings.Contains(artifact.Text, "Update to: "+previous) {
		t.Errorf("text part lacks the Update to marker:\n%s", artifact.Text)
	}
	if !strings.Contains(visible(artifact.HTML), "Update to") || !strings.Contains(artifact.HTML, `href="`+previous+`"`) {
		t.Errorf("html part lacks the Update to marker")
	}
	if blog := artifact.Items[1]; blog.UpdateURL != "" {
		t.Errorf("an Article was marked as an update")
	}
}

// quietStory is a Story the select call will not choose: none of its
// members' Scores reach the floor and it has too little Coverage for
// Headlines.
func quietStory() WindowStory {
	return WindowStory{ID: "story-2", Members: []stories.Member{
		{ArticleID: "q-1", SourceID: "3", SourceTitle: "Guardian", SourceType: sources.Outlet, Title: "Quiet", CanonicalURL: "https://g/1", Score: 1},
		{ArticleID: "q-2", SourceID: "4", SourceTitle: "BBC", SourceType: sources.Outlet, Title: "Quiet too", CanonicalURL: "https://bbc/1", Score: 1},
	}}
}

// chooseOnly selects the given ids among the candidates.
type chooseOnly map[string]bool

func (c chooseOnly) Select(_ context.Context, candidates []Candidate) ([]Choice, error) {
	var out []Choice
	for _, cand := range candidates {
		if c[cand.ID] {
			out = append(out, Choice{ArticleID: cand.ID})
		}
	}
	return out, nil
}

var editionDay = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)

func TestEveryStoryInTheWindowGetsAWriteUpTheDigestsFirst(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []WindowStory{quietStory(), heatingLaw()}, artifacts: map[string]Artifact{}}
	writer := &fakeWriter{}
	_, _, err := NewService(store, chooseOnly{"story-1": true, "blog-1": true}, "https://agregado.example", 3, 10, WithWriter(writer)).
		ForDate(context.Background(), editionDay)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(writer.got, []string{"story-1", "story-2"}) {
		t.Fatalf("written = %v, want the Digest's Story first, then the window's other Story", writer.got)
	}
}

func TestAStorysEmailLineIsTheFirstLineOfItsWriteUp(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []WindowStory{heatingLaw()}, artifacts: map[string]Artifact{}}
	artifact, _, err := NewService(store, &recordingFrontier{}, "https://agregado.example", 3, 10, WithWriter(&fakeWriter{})).
		ForDate(context.Background(), editionDay)
	if err != nil {
		t.Fatal(err)
	}
	story := artifact.Items[0]
	if story.Lede != "Lede of story-1." {
		t.Fatalf("lede = %q", story.Lede)
	}
	if !strings.Contains(artifact.Text, "German parliament passes heating law\n- Lede of story-1.") {
		t.Errorf("text part lacks the Story's lede under its title:\n%s", artifact.Text)
	}
	if strings.Contains(artifact.Text, "Der Bundestag hat das Gesetz beschlossen.") {
		t.Error("the email still shows the headline Article's claims in place of the Write-up's")
	}
	if !strings.Contains(visible(artifact.HTML), "Lede of story-1.") {
		t.Error("html part lacks the Story's lede")
	}
}

func TestADigestLinkOpensTheWriteUpOfItsEdition(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []WindowStory{heatingLaw()}, artifacts: map[string]Artifact{}}
	artifact, _, err := NewService(store, &recordingFrontier{}, "https://agregado.example", 3, 10, WithWriter(&fakeWriter{})).
		ForDate(context.Background(), editionDay)
	if err != nil {
		t.Fatal(err)
	}
	story := artifact.Items[0]
	page := "https://agregado.example/e/2026-12-09/s/story-1"
	if story.ReadURL != page {
		t.Fatalf("link = %s, want the Edition's Story page", story.ReadURL)
	}
	if blog := artifact.Items[1]; blog.ReadURL != "https://agregado.example/articles/blog-1" {
		t.Errorf("an Article's link changed: %s", blog.ReadURL)
	}
}

func TestRebuildingTheSameDateReturnsTheSameEdition(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []WindowStory{heatingLaw()}, artifacts: map[string]Artifact{}}
	writer := &fakeWriter{}
	service := NewService(store, &recordingFrontier{}, "https://agregado.example", 3, 10, WithWriter(writer))
	first, _, err := service.ForDate(context.Background(), editionDay)
	if err != nil {
		t.Fatal(err)
	}
	again, created, err := service.ForDate(context.Background(), editionDay)
	if err != nil || created {
		t.Fatalf("again = created %v, %v", created, err)
	}
	if writer.calls != 1 || again.Text != first.Text || again.Items[0].Lede != first.Items[0].Lede {
		t.Fatalf("writer calls = %d; the rebuilt Edition differs", writer.calls)
	}
}

func TestAWriterFailureSavesNoEdition(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []WindowStory{heatingLaw()}, artifacts: map[string]Artifact{}}
	_, _, err := NewService(store, &recordingFrontier{}, "https://agregado.example", 3, 10, WithWriter(&fakeWriter{fail: errors.New("db down")})).
		ForDate(context.Background(), editionDay)
	if err == nil || len(store.artifacts) != 0 {
		t.Fatalf("err = %v, saved = %d; want an error and nothing saved", err, len(store.artifacts))
	}
}

func TestAStoryWithoutAWriteUpKeepsItsHeadlinesClaims(t *testing.T) {
	h, text := Render(Artifact{Date: editionDay, SelectedCount: 1, CandidateCount: 1, Items: []Item{{Candidate: Candidate{Article: Article{
		ID: "story-1", Kind: KindStory, Title: "T", Coverage: 2,
		Summary: `{"kind":"news","claims":["The headline's claim."],"entities":[]}`}}}}})
	if !strings.Contains(text, "- The headline's claim.") || !strings.Contains(visible(h), "The headline's claim.") {
		t.Errorf("a Story with no Write-up lost its claims:\n%s", text)
	}
}

func TestAStoryAnEarlierDigestShowedIsMarkedAsSeenBefore(t *testing.T) {
	seen := heatingLaw()
	seen.SeenOn = editionDay.AddDate(0, 0, -1)
	for name, rules := range map[string]HeadlineRules{"for you": {}, "headlines": {MinCoverage: 2}} {
		t.Run(name, func(t *testing.T) {
			store := &memoryStore{articles: storyPool(), stories: []WindowStory{seen}, headlines: rules, artifacts: map[string]Artifact{}}
			artifact, _, err := NewService(store, &recordingFrontier{}, "https://agregado.example", 3, 10, WithWriter(&fakeWriter{})).
				ForDate(context.Background(), editionDay)
			if err != nil {
				t.Fatal(err)
			}
			story, page := artifact.Items[0], "https://agregado.example/e/2026-12-08/s/story-1"
			if story.SeenOn == nil || !story.SeenOn.Equal(seen.SeenOn) || story.SeenURL != page {
				t.Fatalf("seen = %v %q, want 2026-12-08 and its page", story.SeenOn, story.SeenURL)
			}
			if !strings.Contains(artifact.Text, "Seen before, in the Digest of Tue, Dec 8: "+page) {
				t.Errorf("text part lacks the marker:\n%s", artifact.Text)
			}
			if !strings.Contains(visible(artifact.HTML), "Seen before") || !strings.Contains(artifact.HTML, `href="`+page+`"`) {
				t.Error("html part lacks the marker")
			}
			if artifact.Items[1].SeenOn != nil || strings.Count(artifact.Text, "Seen before") != 1 {
				t.Error("an item not seen before was marked")
			}
		})
	}
}
