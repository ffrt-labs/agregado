package preferences

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/preferenceexport"
)

func storySignal(vote string, opened *time.Time) preferenceexport.Signal {
	return preferenceexport.Signal{
		Kind: preferenceexport.KindStory, StoryID: "story-1", Title: "German parliament passes heating law",
		Tags: []string{"politics"}, Sources: []string{"NYT", "DW"}, Coverage: 2, Section: "For you",
		Vote: vote, OpenedAt: opened,
	}
}

func TestAStorysVoteIsOneLineOfEvidence(t *testing.T) {
	got := strings.TrimSpace(Evidence([]preferenceexport.Signal{storySignal("up", nil)}))
	want := "- [voted up (strong +)] Story: German parliament passes heating law | tag: politics | sources: NYT, DW | coverage: 2 | section: For you"
	if got != want {
		t.Errorf("evidence =\n%s\nwant\n%s", got, want)
	}
}

func TestAStorysOpenIsWeakEvidence(t *testing.T) {
	opened := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	got := Evidence([]preferenceexport.Signal{storySignal("", &opened)})
	if !strings.HasPrefix(got, "- [opened (weak +)] Story: ") {
		t.Errorf("evidence = %q", got)
	}
}

func TestRegenerationSeesAStoryVoteOnceNotPerArticle(t *testing.T) {
	store := &fakeStore{versions: []string{seed}, sources: []string{SourceManual}}
	rewriter := &fakeRewriter{output: seed}
	if _, err := NewService(store, fakeSignals{storySignal("down", nil)}, rewriter).Regenerate(context.Background()); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(rewriter.evidence), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "voted down") || !strings.Contains(lines[0], "Story:") {
		t.Errorf("evidence = %q, want one Story line", rewriter.evidence)
	}
}

func TestMergedSignalsHoldArticlesAndStories(t *testing.T) {
	merged := preferenceexport.Merge(fakeSignals{{Title: "an Article", Vote: "up"}}, fakeSignals{storySignal("up", nil)})
	got, err := merged.Signals(context.Background())
	if err != nil || len(got) != 2 || got[1].Kind != preferenceexport.KindStory {
		t.Errorf("merged = %+v, %v", got, err)
	}
}
