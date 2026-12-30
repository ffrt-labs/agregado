package ai

import (
	"context"
	"strings"
	"testing"
)

func TestARejectedProfileIsSentBackWithTheReason(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "```markdown\n# PREFERENCES\n```"
	got, err := run.provider.RevisePreferences(context.Background(), "the current profile", "- [voted up (strong +)] Tailscale ACLs",
		"the rejected profile", `section "Topics I want" has 13 bullets; the limit is 12`)
	if err != nil || got != "# PREFERENCES" {
		t.Fatalf("RevisePreferences() = %q, %v", got, err)
	}
	system, user := run.stub.messages()
	if system != DefaultPrompts[OpPreferenceRegen] {
		t.Errorf("system = %q, want the regeneration's own prompt", system)
	}
	for _, want := range []string{"the current profile", "Tailscale ACLs", "the rejected profile", "has 13 bullets; the limit is 12"} {
		if !strings.Contains(user, want) {
			t.Errorf("user message lacks %q:\n%s", want, user)
		}
	}
	run.generationOf(t, OpPreferenceRegen) // one call, traced as the same operation
}

// The model can only keep to the limits it is told. They are the ones in
// internal/preferences (Validate and checkConcise).
func TestTheRegenerationPromptStatesEveryLimit(t *testing.T) {
	for _, want := range []string{"120 characters at most", "at most 12 bullets per section", "placeholders count", `no "e.g."`, `no "such as"`, `no "for example"`, "8,000 bytes"} {
		if !strings.Contains(DefaultPrompts[OpPreferenceRegen], want) {
			t.Errorf("the prompt does not say %q", want)
		}
	}
}
