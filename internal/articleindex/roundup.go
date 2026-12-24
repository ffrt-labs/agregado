package articleindex

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"go.opentelemetry.io/otel/attribute"

	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/telemetry"
)

// A Roundup's issue is split into items, each its own Article (#254,
// CONTEXT.md: Roundup). The Bridge still serves one entry per issue
// (ADR-0007): the split happens here, during Enrichment.

// SourceTypes tells which Sources are Roundups or Listings.
type SourceTypes interface {
	// SourceType is the Source's type, "" when untyped.
	SourceType(ctx context.Context, sourceID string) (sources.Type, error)
}

// RoundupItem is one item of an issue as the split model returns it.
type RoundupItem struct {
	Title, Blurb, LinksTo string
}

// Splitter splits a Roundup issue into its items with one model call.
type Splitter interface {
	SplitRoundup(ctx context.Context, title, content string) ([]RoundupItem, error)
}

// WithRoundups splits the issues of Sources typed Roundup into item
// Articles. Without it every issue is one Article, as before #254.
func WithRoundups(types SourceTypes, splitter Splitter) Option {
	return func(s *Service) { s.types, s.splitter = types, splitter }
}

// kind is the Kind a new Record from sourceID starts as.
func (s *Service) kind(ctx context.Context, sourceID string) (Kind, error) {
	if s.types == nil || sourceID == "" {
		return KindArticle, nil
	}
	typ, err := s.types.SourceType(ctx, sourceID)
	if err != nil {
		return "", fmt.Errorf("source type: %w", err)
	}
	switch {
	case typ == sources.Roundup && s.splitter != nil:
		return KindRoundupIssue, nil
	case typ == sources.Listings && s.listings != nil:
		return KindListingsIssue, nil
	}
	return KindArticle, nil
}

// split turns a newly claimed issue into its item Articles, enriches each,
// then completes the issue. The issue's claim is the idempotency boundary:
// a re-delivered issue is never split again. Items are claimed by their own
// URL, so a split that stopped half-way never duplicates one. An item that
// fails stays failed on its own; the issue still completes.
func (s *Service) split(ctx context.Context, issue Record, request Request) (Record, error) {
	ctx, span := telemetry.StartTrace(ctx, s.tracer, "roundup-split", telemetry.ArticleIndexKey(issue.ID),
		telemetry.TraceMetadata("record_id").String(issue.ID),
		attribute.StringSlice(telemetry.AttrTraceTags, []string{request.SourceID}))
	defer span.End()
	fail := func(err error) (Record, error) {
		telemetry.Fail(span, err.Error())
		return s.fail(ctx, issue, err)
	}

	content, _, err := s.content(ctx, request)
	if err != nil {
		return fail(err)
	}
	markdown := issueMarkdown(content)
	found, err := s.splitter.SplitRoundup(ctx, request.Title, markdown)
	if err != nil {
		return fail(fmt.Errorf("roundup split: %w", err))
	}
	items := usableItems(found, markdown, content)
	if len(items) == 0 {
		return fail(fmt.Errorf("roundup split found no items"))
	}

	enriched := 0
	for i, item := range items {
		if s.enrichItem(ctx, issue, request, i+1, item) {
			enriched++
		}
	}
	output, _ := json.Marshal(map[string]any{"items": len(items), "enriched": enriched})
	span.SetAttributes(attribute.String(telemetry.AttrObsOutput, string(output)))
	slog.Info("articleindex: Roundup issue split", "component", "articleindex", "issue_id", issue.ID,
		"items", len(items), "enriched", enriched)

	if err := s.store.CompleteIssue(ctx, issue.ID); err != nil {
		return issue, err
	}
	issue.Status = Complete
	return issue, nil
}

// enrichItem claims and enriches item n of issue. It reports whether the
// item is a newly completed Article.
func (s *Service) enrichItem(ctx context.Context, issue Record, request Request, n int, item RoundupItem) bool {
	record, created, err := s.store.Create(ctx, Record{
		MinifluxEntryID: issue.MinifluxEntryID, SourceID: issue.SourceID, CanonicalURL: ItemURL(issue.CanonicalURL, n),
		Title: item.Title, Author: issue.Author, PublishedAt: issue.PublishedAt,
		Kind: KindRoundupItem, ParentID: issue.ID, Position: n, LinksTo: item.LinksTo,
	})
	if err != nil {
		slog.Warn("articleindex: claiming a Roundup item failed", "component", "articleindex", "issue_id", issue.ID, "position", n, "err", err)
		return false
	}
	if !created {
		return false
	}
	itemRequest := request
	itemRequest.CanonicalURL, itemRequest.Title = record.CanonicalURL, record.Title
	ctx, span := s.startTrace(ctx, record, itemRequest)
	defer span.End()
	checks := codeChecks{sink: s.scores, traceKey: telemetry.ArticleIndexKey(record.ID), at: time.Now()}
	record, err = s.enrichContent(ctx, record, record.Title, item.Blurb, false, checks)
	if err != nil {
		telemetry.Fail(span, err.Error())
		slog.Warn("articleindex: Roundup item failed", "component", "articleindex", "issue_id", issue.ID, "item_id", record.ID, "err", err)
		return false
	}
	return true
}

// ItemURL keys item n of the issue at issueURL: the issue's permalink with
// #n in place of any fragment.
func ItemURL(issueURL string, n int) string {
	base, _, _ := strings.Cut(issueURL, "#")
	return base + "#" + strconv.Itoa(n)
}

// htmlTagRe spots content that is HTML (Bridge readable_content, feed
// content) rather than fetched Markdown.
var htmlTagRe = regexp.MustCompile(`(?i)<(a|p|div|br|li|h[1-6]|table|td|span)[\s>/]`)

// issueMarkdown is the issue as the split model reads it: Markdown, whose
// links survive (stripping HTML would drop every href).
func issueMarkdown(content string) string {
	if !htmlTagRe.MatchString(content) {
		return content
	}
	markdown, err := htmltomarkdown.ConvertString(content)
	if err != nil || strings.TrimSpace(markdown) == "" {
		return content
	}
	return strings.TrimSpace(markdown)
}

// maxItemTitleRunes bounds a title made from a blurb.
const maxItemTitleRunes = 120

// usableItems keeps the items with a blurb. A link the issue does not hold
// is dropped (the model may invent one), and kept links are normalized.
func usableItems(found []RoundupItem, markdown, content string) []RoundupItem {
	var out []RoundupItem
	for _, item := range found {
		item.Blurb = strings.TrimSpace(item.Blurb)
		if item.Blurb == "" {
			continue
		}
		item.Title = strings.TrimSpace(item.Title)
		if item.Title == "" {
			item.Title = titleFrom(item.Blurb)
		}
		link := strings.TrimSpace(item.LinksTo)
		if link != "" && !inIssue(link, markdown, content) {
			slog.Warn("articleindex: Roundup item link is not in the issue, dropped", "component", "articleindex", "links_to", link)
			link = ""
		}
		item.LinksTo = stories.NormalizeLink(link)
		out = append(out, item)
	}
	return out
}

func inIssue(link, markdown, content string) bool {
	if strings.Contains(markdown, link) || strings.Contains(content, link) || strings.Contains(content, html.EscapeString(link)) {
		return true
	}
	// html-to-markdown may percent-encode what the HTML left raw.
	if decoded, err := url.PathUnescape(link); err == nil && decoded != link {
		return strings.Contains(content, decoded) || strings.Contains(markdown, decoded)
	}
	return false
}

// titleFrom is the blurb's first sentence, bounded.
func titleFrom(blurb string) string {
	title := blurb
	if i := strings.IndexAny(blurb, ".!?"); i > 0 {
		title = blurb[:i+1]
	}
	if r := []rune(title); len(r) > maxItemTitleRunes {
		title = strings.TrimSpace(string(r[:maxItemTitleRunes])) + "…"
	}
	return title
}
