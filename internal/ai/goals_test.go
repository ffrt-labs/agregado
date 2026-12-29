package ai

import (
	"context"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/goals"
)

var activeGoals = goals.List{
	{ID: 11, Text: goals.Text{Title: "Learn sailing", Why: "A trip in June"}, Active: true},
	{ID: 7, Text: goals.Text{Title: "Build a shed", Why: "The bikes rust"}, Active: true},
}

func TestMatchGoalReadsTheModelsAnswer(t *testing.T) {
	for answer, want := range map[string]int64{
		`{"about":"tying knots on a boat","goal":1}`:      11,
		"```json\n{\"about\":\"timber\",\"goal\":2}\n```": 7,
		`{"about":"a football result","goal":0}`:          0,
	} {
		run := newRun(t, nil)
		run.stub.answer = answer
		got, err := run.provider.MatchGoal(context.Background(), "Ten knots", "Which knot to use, and when.", activeGoals)
		if err != nil || got != want {
			t.Errorf("%q: got %d, %v; want %d", answer, got, err, want)
		}
		_, user := run.stub.messages()
		for _, part := range []string{"1. Learn sailing (A trip in June)", "2. Build a shed (The bikes rust)", "Ten knots", "Which knot to use, and when."} {
			if !strings.Contains(user, part) {
				t.Errorf("user message lacks %q: %q", part, user)
			}
		}
	}
}

// Stored as "no Goal", a bad answer would hold until the Goals change.
func TestMatchGoalRejectsAnAnswerThatNamesNoGoalGiven(t *testing.T) {
	for _, answer := range []string{"the first one", `{"about":"x"}`, `{"about":"x","goal":3}`, `{"about":"x","goal":-1}`} {
		run := newRun(t, nil)
		run.stub.answer = answer
		if got, err := run.provider.MatchGoal(context.Background(), "x", "", activeGoals); err == nil {
			t.Errorf("answer %q was read as %d", answer, got)
		}
	}
}

func TestGoalMatchIsRoutedAndSeededLikeTheOtherOperations(t *testing.T) {
	if _, ok := DefaultTemplate(OpGoalMatch); !ok {
		t.Fatal("goal_match has no prompt template, so it cannot be seeded in Langfuse")
	}
	if _, err := ParseOperationRoutes("goal_match=anthropic:claude-haiku"); err != nil {
		t.Fatal(err)
	}
}
