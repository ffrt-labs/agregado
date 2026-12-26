package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/felipeafreitas/agregado/internal/writeups"
)

// ThreadReport is what the continuation judge reads of one Story: the
// earlier one as its Write-up told it, the newer one as its headline
// Article's Summary tells it.
type ThreadReport struct {
	Title, Summary, Date string
}

// Continues asks whether newer is a new development of the event earlier
// reported (#257): the cheap confirming call after two Stories were found
// near each other. The same topic but another event is "no".
func (p *CloudflareProvider) Continues(ctx context.Context, earlier, newer ThreadReport) (bool, error) {
	result, err := p.completeTemplate(ctx, OpContinuation, map[string]string{
		"earlier_title": earlier.Title, "earlier_summary": flattenSummary(earlier.Summary), "earlier_date": earlier.Date,
		"newer_title": newer.Title, "newer_summary": flattenSummary(newer.Summary), "newer_date": newer.Date,
	}, shortAnswerOptions)
	if err != nil {
		return false, err
	}
	return yesNo(OpContinuation, result)
}

// previousWriteUp is the {{previous}} variable of write_up: the earlier
// Story's Write-up summary with its Edition's date, "(none)" for a Story
// that continues none.
func previousWriteUp(p *writeups.Previous, joined []string) string {
	if p == nil {
		return "(none)"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From the Edition of %s:", p.Date.Format("2006-01-02"))
	for _, paragraph := range p.WriteUp.Summary {
		var sentences []string
		for _, c := range paragraph {
			if t := strings.TrimSpace(c.Text); t != "" {
				sentences = append(sentences, t)
			}
		}
		if len(sentences) > 0 {
			b.WriteString("\n" + strings.Join(sentences, " "))
		}
	}
	if len(joined) > 0 {
		fmt.Fprintf(&b, "\n\nThis Write-up told this same Story. Articles that joined since: %s. The first sentence says what they add to it; if they add nothing new, it says plainly what happened, without calling it new.", strings.Join(joined, ", "))
	}
	return b.String()
}
