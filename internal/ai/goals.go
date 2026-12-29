package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/felipeafreitas/agregado/internal/goals"
)

// goalMatchOptions fit a few words and a number.
var goalMatchOptions = callOptions{MaxCompletionTokens: 80, DisableThinking: true}

// MatchGoal asks which of the active Goals a Bookmark serves (#311,
// ADR-0019), 0 for none: one cheap call on its title and a few lines of its
// text. It is never a Score, and PREFERENCES.md has no part in it.
func (p *CloudflareProvider) MatchGoal(ctx context.Context, title, extract string, active goals.List) (int64, error) {
	lines := make([]string, len(active))
	for i, g := range active {
		lines[i] = fmt.Sprintf("%d. %s (%s)", i+1, g.Title, g.Why)
	}
	result, err := p.completeTemplate(ctx, OpGoalMatch, map[string]string{
		"goals": strings.Join(lines, "\n"), "title": title, "extract": extract,
	}, goalMatchOptions)
	if err != nil {
		return 0, err
	}
	// The model says what the article is about first because that makes it
	// read it; the words are kept only in the trace. So an error, which is
	// logged, says no more than that the answer was no use.
	var answer struct {
		Goal *int `json:"goal"`
	}
	if err := json.Unmarshal([]byte(extractJSON(result)), &answer); err != nil {
		return 0, unusable(fmt.Errorf("%s: the answer is not the JSON asked for", OpGoalMatch))
	}
	switch {
	case answer.Goal == nil || *answer.Goal < 0 || *answer.Goal > len(active):
		return 0, unusable(fmt.Errorf("%s: the answer names no Goal given", OpGoalMatch))
	case *answer.Goal == 0:
		return 0, nil
	}
	return active[*answer.Goal-1].ID, nil
}
