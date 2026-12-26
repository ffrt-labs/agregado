package ai

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/writeups"
)

func TestContinuationReadsTheModelsYesOrNo(t *testing.T) {
	for answer, want := range map[string]bool{"yes": true, "Yes.": true, "no": false, " No\n": false} {
		run := newRun(t, nil)
		run.stub.answer = answer
		got, err := run.provider.Continues(context.Background(),
			ThreadReport{Title: "Rail workers walk out", Summary: "Rail workers walked out on Monday.", Date: "2026-12-08"},
			ThreadReport{Title: "Strike enters its second day", Summary: `{"kind":"news","claims":["Talks resumed."]}`, Date: "2026-12-09"})
		if err != nil {
			t.Fatalf("%q: %v", answer, err)
		}
		if got != want {
			t.Errorf("%q: got %v, want %v", answer, got, want)
		}
		_, user := run.stub.messages()
		for _, s := range []string{"Rail workers walked out on Monday.", "2026-12-08", "news: Talks resumed.", "2026-12-09"} {
			if !strings.Contains(user, s) {
				t.Errorf("user message lacks %q:\n%s", s, user)
			}
		}
	}
}

func TestContinuationIsAShortRoutedCallThatRejectsOtherAnswers(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "maybe"
	if _, err := run.provider.Continues(context.Background(), ThreadReport{Title: "a"}, ThreadReport{Title: "b"}); err == nil {
		t.Error("an answer that is neither yes nor no was accepted")
	}
	if got := run.generationOf(t, OpContinuation)["gen_ai.request.max_tokens"]; got != "32" {
		t.Errorf("max tokens = %q, want 32", got)
	}
	if _, ok := DefaultTemplate(OpContinuation); !ok {
		t.Error("continuation has no prompt template, so it cannot be seeded in Langfuse")
	}
	if _, err := ParseOperationRoutes("continuation=openrouter:x"); err != nil {
		t.Errorf("continuation cannot be routed: %v", err)
	}
	if !strings.Contains(DefaultPrompts[OpContinuation], "same topic") {
		t.Error("the prompt must say that the same topic is not enough")
	}
}

func TestAContinuationsWriteUpIsGivenThePreviousWriteUp(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = `{"summary":[[{"text":"Talks resumed.","cites":["A1"]}]]}`
	in := writeUpInput()
	in.Previous = &writeups.Previous{StoryID: "s0", Date: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
		WriteUp: writeups.WriteUp{Summary: [][]writeups.Claim{{{Text: "Rail workers walked out.", Cites: []string{"x"}}}, {{Text: "Trains stopped.", Cites: []string{"x"}}}}}}
	if _, err := run.provider.WriteUp(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	system, user := run.stub.messages()
	for _, s := range []string{"2026-12-08", "Rail workers walked out.", "Trains stopped."} {
		if !strings.Contains(user, s) {
			t.Errorf("user message lacks %q:\n%s", s, user)
		}
	}
	if !strings.Contains(system, "new") {
		t.Errorf("the prompt must ask a continuation to open with what is new:\n%s", system)
	}
}

func TestAStoryOfItsOwnIsToldItHasNoPreviousWriteUp(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = `{"summary":[[{"text":"Passed.","cites":["A1"]}]]}`
	if _, err := run.provider.WriteUp(context.Background(), writeUpInput()); err != nil {
		t.Fatal(err)
	}
	if _, user := run.stub.messages(); !strings.Contains(user, "Previous Write-up:\n(none)") {
		t.Errorf("user message = %s", user)
	}
}

func TestAReturningStorysWriteUpIsToldWhichArticlesJoined(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = `{"summary":[[{"text":"Talks resumed.","cites":["A1"]}]]}`
	in := writeUpInput()
	in.Previous = &writeups.Previous{StoryID: "s1", Date: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
		WriteUp: writeups.WriteUp{Summary: [][]writeups.Claim{{{Text: "Rail workers walked out.", Cites: []string{"x"}}}}}}
	in.Joined = []string{"A2", "A3"}
	if _, err := run.provider.WriteUp(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if _, user := run.stub.messages(); !strings.Contains(user, "Rail workers walked out.") || !strings.Contains(user, "joined since: A2, A3.") {
		t.Errorf("user message = %s", user)
	}
}
