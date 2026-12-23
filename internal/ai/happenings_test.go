package ai

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/happenings"
)

func decemberDay(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

var (
	storedLanterns = happenings.Stored{
		Happening: happenings.Happening{ID: "1", Title: "Lantern garden at the Orangerie", Description: "A thousand lanterns.", Venue: "Alte Orangerie",
			When: happenings.When{Start: decemberDay(18), End: decemberDay(31)}},
		Headlines: []string{"Leuchtgarten in der Orangerie", "Noch mehr Laternen"},
	}
	newLanterns = happenings.Happening{Title: "Lantern garden", Venue: "Alte Orangerie, Lichtenrade", Time: "17:00",
		When:      happenings.When{Start: decemberDay(25), End: decemberDay(26), Days: []time.Time{decemberDay(25), decemberDay(26)}},
		Announced: happenings.Announcement{Headline: "Winter lights at the Orangery"}}
)

func TestSameHappeningReadsTheModelsAnswer(t *testing.T) {
	for answer, want := range map[string]bool{
		`{"stored":"lanterns","new":"lanterns","same":true}`:                           true,
		"```json\n{\"stored\":\"lanterns\",\"new\":\"a concert\",\"same\":false}\n```": false,
	} {
		run := newRun(t, nil)
		run.stub.answer = answer
		got, err := run.provider.SameHappening(context.Background(), storedLanterns, newLanterns)
		if err != nil || got != want {
			t.Errorf("%q: got %v, %v; want %v", answer, got, err, want)
		}
		_, user := run.stub.messages()
		for _, part := range []string{"Lantern garden at the Orangerie", "Leuchtgarten in der Orangerie; Noch mehr Laternen", "2026-12-18 to 2026-12-31",
			"Winter lights at the Orangery", "2026-12-25, 2026-12-26 at 17:00", "Alte Orangerie, Lichtenrade"} {
			if !strings.Contains(user, part) {
				t.Errorf("user message lacks %q: %q", part, user)
			}
		}
	}
}

// An assumed date is not put to the model as one the newsletter gave.
func TestSameHappeningSaysWhichDatesAreNotGiven(t *testing.T) {
	stored, entry := storedLanterns, newLanterns
	stored.When.NoStart = true
	entry.When = happenings.When{Start: decemberDay(27), End: decemberDay(31), NoEnd: true}
	run := newRun(t, nil)
	run.stub.answer = `{"stored":"a","new":"b","same":false}`
	if _, err := run.provider.SameHappening(context.Background(), stored, entry); err != nil {
		t.Fatal(err)
	}
	_, user := run.stub.messages()
	for _, part := range []string{"When: until 2026-12-31, no opening date given\n", "When: from 2026-12-27 at 17:00, no end date given\n"} {
		if !strings.Contains(user, part) {
			t.Errorf("user message lacks %q: %q", part, user)
		}
	}
}

func TestSameHappeningRejectsAnAnswerWithoutAVerdict(t *testing.T) {
	for _, answer := range []string{"yes, probably", `{"stored":"a","new":"a"}`} {
		run := newRun(t, nil)
		run.stub.answer = answer
		if _, err := run.provider.SameHappening(context.Background(), storedLanterns, newLanterns); err == nil {
			t.Errorf("answer %q was accepted", answer)
		}
	}
}

func TestHappeningMatchIsRoutedAndSeededLikeTheOtherOperations(t *testing.T) {
	if _, ok := DefaultTemplate(OpHappeningMatch); !ok {
		t.Fatal("happening_match has no prompt template, so it cannot be seeded in Langfuse")
	}
	if _, err := ParseOperationRoutes("happening_match=anthropic:claude-haiku"); err != nil {
		t.Fatal(err)
	}
}
