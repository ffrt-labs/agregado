package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/felipeafreitas/agregado/internal/writeups"
)

// writeUpOptions leave room for a 2–3 paragraph summary, five highlights
// and the optional sections, as cited JSON, without a reasoning trace.
var writeUpOptions = callOptions{MaxCompletionTokens: 4096, DisableThinking: true}

// WriteUp writes a Story's draft Write-up from its Articles (#256). The
// draft cites Articles by ref; writeups.Validate checks it.
func (p *CloudflareProvider) WriteUp(ctx context.Context, in writeups.Input) (writeups.Draft, error) {
	result, err := p.completeTemplate(ctx, OpWriteUp, map[string]string{
		"articles": writeUpArticles(in.Articles),
		"images":   writeUpImages(in.Images),
		"previous": previousWriteUp(in.Previous, in.Joined),
	}, writeUpOptions)
	if err != nil {
		return writeups.Draft{}, err
	}
	var draft writeups.Draft
	if err := json.Unmarshal([]byte(extractJSON(result)), &draft); err != nil {
		return writeups.Draft{}, fmt.Errorf("decode write-up: %w", err)
	}
	return draft, nil
}

func writeUpArticles(articles []writeups.InputArticle) string {
	var b strings.Builder
	for _, a := range articles {
		fmt.Fprintf(&b, "[%s] %s", a.Ref, a.Source)
		if a.Published != "" {
			fmt.Fprintf(&b, ", published %s", a.Published)
		}
		fmt.Fprintf(&b, "\nTitle: %s\n%s\n\n", a.Title, strings.TrimSpace(a.Content))
	}
	return strings.TrimSpace(b.String())
}

func writeUpImages(images []writeups.InputImage) string {
	if len(images) == 0 {
		return "(none)"
	}
	var lines []string
	for _, i := range images {
		lines = append(lines, fmt.Sprintf("[%s] from %s: %s %s", i.Ref, i.ArticleRef, i.Alt, i.URL))
	}
	return strings.Join(lines, "\n")
}
