package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/felipeafreitas/agregado/internal/happenings"
	"github.com/felipeafreitas/agregado/internal/textutil"
)

// Listings is a Listings issue as the extract call returns it. Its dates
// are the model's claims: the caller (internal/articleindex) checks them,
// and the links, against the issue.
type Listings struct {
	Period  ListingsPeriod  `json:"period"`
	Entries []ListingsEntry `json:"entries"`
}

// ListingsPeriod is the days the issue covers (YYYY-MM-DD), "" when it does
// not say.
type ListingsPeriod struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// ListingsEntry is one thing to go to. Its dates are either specific days or
// a range from From to Until, each of which may be "".
type ListingsEntry struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Headline    string   `json:"headline"`
	DateText    string   `json:"date_text"`
	Dates       []string `json:"dates"`
	From        string   `json:"from"`
	Until       string   `json:"until"`
	Time        string   `json:"time"`
	Venue       string   `json:"venue"`
	District    string   `json:"district"`
	Link        string   `json:"link"`
}

// listingsExtractOptions leave room for about 40 entries, which are longer
// than a Roundup's items, without a reasoning trace.
var listingsExtractOptions = callOptions{MaxCompletionTokens: 12288, DisableThinking: true}

// ExtractListings reads a Listings issue's entries with one call (#288).
// content keeps its links (Markdown); it is truncated, never stripped. The
// issue's dates are read against published's day in Berlin.
func (p *CloudflareProvider) ExtractListings(ctx context.Context, title, content string, published time.Time) (Listings, error) {
	result, err := p.completeTemplate(ctx, OpListingsExtract, map[string]string{
		"title":     title,
		"published": happenings.Day(published).Format("Monday, 2006-01-02"),
		"content":   textutil.Truncate(content, issueMaxContentChars),
	}, listingsExtractOptions)
	if err != nil {
		return Listings{}, err
	}
	var out Listings
	if err := json.Unmarshal([]byte(extractJSON(result)), &out); err != nil {
		return Listings{}, unusable(fmt.Errorf("decode listings extract: %w", err))
	}
	return out, nil
}
