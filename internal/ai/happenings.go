package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/happenings"
)

// happeningMatchOptions fit two short names and the verdict.
var happeningMatchOptions = callOptions{MaxCompletionTokens: 160, DisableThinking: true}

// SameHappening asks whether entry announces a stored Happening again (#290,
// ADR-0018): the cheap confirming call after both were found at one venue on
// overlapping dates. It reads the stored one with every headline it was
// announced under.
func (p *CloudflareProvider) SameHappening(ctx context.Context, stored happenings.Stored, entry happenings.Happening) (bool, error) {
	result, err := p.completeTemplate(ctx, OpHappeningMatch, map[string]string{
		"stored": describeHappening(stored.Happening, stored.Headlines),
		"new":    describeHappening(entry, []string{entry.Announced.Headline}),
	}, happeningMatchOptions)
	if err != nil {
		return false, err
	}
	// The model names both first because that makes it compare them; the
	// names are kept only in the trace.
	var answer struct {
		Same *bool `json:"same"`
	}
	if err := json.Unmarshal([]byte(extractJSON(result)), &answer); err != nil {
		return false, fmt.Errorf("%s: answer %q: %w", OpHappeningMatch, result, err)
	}
	if answer.Same == nil {
		return false, fmt.Errorf("%s: answer %q has no verdict", OpHappeningMatch, result)
	}
	return *answer.Same, nil
}

func describeHappening(h happenings.Happening, headlines []string) string {
	when := h.When.Start.Format(time.DateOnly) + " to " + h.When.End.Format(time.DateOnly)
	if !h.When.Run() {
		days := make([]string, len(h.When.Days))
		for i, d := range h.When.Days {
			days[i] = d.Format(time.DateOnly)
		}
		when = strings.Join(days, ", ")
	}
	if h.Time != "" {
		when += " at " + h.Time
	}
	return fmt.Sprintf("Title: %s\nOriginal headline: %s\nDescription: %s\nWhen: %s\nVenue: %s",
		h.Title, strings.Join(headlines, "; "), h.Description, when, h.Venue)
}
