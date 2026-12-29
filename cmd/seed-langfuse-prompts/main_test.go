package main

import (
	"context"
	"io"
	"testing"

	"github.com/felipeafreitas/agregado/internal/ai"
)

type recordingSeeder struct{ seeded []ai.Prompt }

func (s *recordingSeeder) Seed(_ context.Context, p ai.Prompt) (bool, error) {
	s.seeded = append(s.seeded, p)
	return true, nil
}

func TestSeedCreatesEveryTemplateOperationFromTheInCodeDefault(t *testing.T) {
	lf := &recordingSeeder{}
	if err := seed(context.Background(), lf, io.Discard); err != nil {
		t.Fatal(err)
	}
	want := map[string]ai.Prompt{
		"agregado/article_summary": {System: ai.DefaultPrompts[ai.OpArticleSummary], User: "Title: {{title}}\n\nContent: {{content}}"},
		"agregado/categorize": {
			System: ai.DefaultPrompts[ai.OpCategorize] + " Allowed slugs: {{allowed_slugs}}.",
			User:   "Title: {{title}}\n\nContent: {{content}}",
		},
		"agregado/digest_select":    {System: ai.DefaultPrompts[ai.OpDigestSelect], User: "Candidates:\n{{candidates}}"},
		"agregado/preference_score": {System: ai.DefaultPrompts[ai.OpPreferenceScore], User: "PREFERENCES.md:\n{{preferences}}\n\nTitle: {{title}}\n\nContent: {{content}}"},
		"agregado/roundup_split":    {System: ai.DefaultPrompts[ai.OpRoundupSplit], User: "Issue: {{title}}\n\n{{content}}"},
		"agregado/listings_extract": {System: ai.DefaultPrompts[ai.OpListingsExtract], User: "Issue: {{title}}\nPublished: {{published}}\n\n{{content}}"},
		"agregado/happening_match":  {System: ai.DefaultPrompts[ai.OpHappeningMatch], User: "Stored:\n{{stored}}\n\nNew:\n{{new}}\n\nAre they the same thing to go to?"},
		"agregado/goal_match":       {System: ai.DefaultPrompts[ai.OpGoalMatch], User: "Goals:\n{{goals}}\n\nArticle title: {{title}}\nArticle text: {{extract}}\n\nWhich goal does the article help with?"},
		"agregado/story_match": {System: ai.DefaultPrompts[ai.OpStoryMatch],
			User: "The Story's articles so far:\n\n{{story_articles}}\n\nNew article (published {{article_published}}):\n{{article_title}}\n{{article_summary}}\n\nDoes the new article belong to the Story?"},
		"agregado/write_up": {System: ai.DefaultPrompts[ai.OpWriteUp], User: "Articles:\n\n{{articles}}\n\nImages:\n{{images}}\n\nPrevious Write-up:\n{{previous}}"},
		"agregado/continuation": {System: ai.DefaultPrompts[ai.OpContinuation],
			User: "Earlier story (Edition of {{earlier_date}}):\n{{earlier_title}}\n{{earlier_summary}}\n\nNewer story ({{newer_date}}):\n{{newer_title}}\n{{newer_summary}}\n\nIs the newer story a new development of the earlier story's event?"},
	}
	if len(lf.seeded) != len(want) {
		t.Fatalf("seeded %d prompts, want %d", len(lf.seeded), len(want))
	}
	for _, got := range lf.seeded {
		w, ok := want[got.Name]
		if !ok || got.System != w.System || got.User != w.User {
			t.Fatalf("seeded %+v, want the in-code default %+v", got, w)
		}
	}
}

func TestSeedLeavesLegacyOperationsAlone(t *testing.T) {
	lf := &recordingSeeder{}
	if err := seed(context.Background(), lf, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, got := range lf.seeded {
		for _, legacy := range []string{ai.OpScore, ai.OpSummarize, ai.OpDigest, ai.OpReason} {
			if got.Name == ai.PromptName(legacy) {
				t.Fatalf("seeded legacy operation %s", got.Name)
			}
		}
	}
}
