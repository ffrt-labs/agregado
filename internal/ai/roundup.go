package ai

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/felipeafreitas/agregado/internal/textutil"
)

// RoundupItem is one item of a Roundup issue as the split call returns it.
// The caller (internal/articleindex) owns the contract: it checks LinksTo
// against the issue and drops items it cannot use.
type RoundupItem struct {
	Title   string `json:"title"`
	Blurb   string `json:"blurb"`
	LinksTo string `json:"links_to"`
}

// roundupMaxContentChars is the split call's own input cap. The Article
// calls' AI_MAX_CONTENT_CHARS (8000) would cut a TLDR-sized issue in half
// and lose its last items.
const roundupMaxContentChars = 60000

// roundupSplitOptions leave room for about 40 items of title, blurb and link
// without a reasoning trace.
var roundupSplitOptions = callOptions{MaxCompletionTokens: 8192, DisableThinking: true}

// SplitRoundup splits a Roundup issue into its items with one call (#254).
// content keeps its links (Markdown); it is truncated, never stripped.
func (p *CloudflareProvider) SplitRoundup(ctx context.Context, title, content string) ([]RoundupItem, error) {
	result, err := p.completeTemplate(ctx, OpRoundupSplit, map[string]string{
		"title":   title,
		"content": textutil.Truncate(content, roundupMaxContentChars),
	}, roundupSplitOptions)
	if err != nil {
		return nil, err
	}
	var response struct {
		Items []RoundupItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(extractJSON(result)), &response); err != nil {
		return nil, fmt.Errorf("decode roundup split: %w", err)
	}
	return response.Items, nil
}
