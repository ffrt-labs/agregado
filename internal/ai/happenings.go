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
	first, last := h.When.Start.Format(time.DateOnly), h.When.End.Format(time.DateOnly)
	at := ""
	if h.Time != "" {
		at = " at " + h.Time
	}
	var when string
	switch {
	case !h.When.Run():
		days := make([]string, len(h.When.Days))
		for i, d := range h.When.Days {
			days[i] = d.Format(time.DateOnly)
		}
		when = strings.Join(days, ", ") + at
	case h.When.NoStart && h.When.NoEnd:
		when = "on since " + first + " or earlier" + at + ", no opening or end date given"
	case h.When.NoStart:
		when = "until " + last + at + ", no opening date given"
	case h.When.NoEnd:
		when = "from " + first + at + ", no end date given"
	default:
		when = first + " to " + last + at
	}
	return fmt.Sprintf("Title: %s\nOriginal headline: %s\nDescription: %s\nWhen: %s\nVenue: %s",
		h.Title, strings.Join(headlines, "; "), h.Description, when, h.Venue)
}
