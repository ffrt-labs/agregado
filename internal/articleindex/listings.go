package articleindex

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/felipeafreitas/agregado/internal/happenings"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/telemetry"
)

// A Listings issue becomes Happenings and nothing else (#288, ADR-0018): no
// Article, so no Summary, Score, tag or Story. As for a Roundup, the issue's
// row is only the claim that makes a re-delivery a no-op.

// Listings is an issue as the extract model reads it: the period it covers
// and its entries, dates as YYYY-MM-DD, none of it checked.
type Listings struct {
	PeriodStart, PeriodEnd string
	Entries                []ListingsEntry
}

// ListingsEntry is one entry of a Listings issue: specific Dates, or a range
// From and Until. DateText is the words they were read from.
type ListingsEntry struct {
	Title, Description, Headline, DateText string
	Dates                                  []string
	From, Until, Time                      string
	Venue, District, Link                  string
}

// ListingsExtractor reads a Listings issue's entries with one model call.
type ListingsExtractor interface {
	ExtractListings(ctx context.Context, title, content string, published time.Time) (Listings, error)
}

// HappeningStore keeps Happenings.
type HappeningStore interface {
	// SaveHappenings stores what one issue announced and completes the
	// issue, both or neither.
	SaveHappenings(ctx context.Context, issueID string, found []happenings.Happening) error
}

// LinkResolver follows a link to its final address (internal/ingestion/fetch).
type LinkResolver interface {
	Resolve(ctx context.Context, link string) (string, error)
}

type listingsDeps struct {
	extractor ListingsExtractor
	store     HappeningStore
	links     LinkResolver
}

// WithListings turns the issues of Sources typed Listings into Happenings.
// Without it such an issue is one Article.
func WithListings(types SourceTypes, extractor ListingsExtractor, store HappeningStore, links LinkResolver) Option {
	return func(s *Service) {
		s.types, s.listings = types, &listingsDeps{extractor: extractor, store: store, links: links}
	}
}

// extractListings turns a newly claimed issue into Happenings. An entry
// whose dates fail a check is kept as date unclear.
func (s *Service) extractListings(ctx context.Context, issue Record, request Request) (Record, error) {
	ctx, span := telemetry.StartTrace(ctx, s.tracer, "listings-extract", telemetry.ArticleIndexKey(issue.ID),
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
	published := time.Now()
	if request.PublishedAt != nil {
		published = *request.PublishedAt
	}
	markdown := issueMarkdown(content)
	found, err := s.listings.extractor.ExtractListings(ctx, request.Title, markdown, published)
	if err != nil {
		return fail(fmt.Errorf("listings extract: %w", err))
	}
	period, stated := happenings.IssuePeriod(found.PeriodStart, found.PeriodEnd, published)
	if !stated {
		slog.Warn("articleindex: Listings issue gives no usable period, using the week from its publication", "component", "articleindex",
			"issue_id", issue.ID, "start", found.PeriodStart, "end", found.PeriodEnd)
	}

	var out []happenings.Happening
	unclear := 0
	for _, entry := range found.Entries {
		title := cmp.Or(strings.TrimSpace(entry.Title), strings.TrimSpace(entry.Headline))
		if title == "" {
			continue
		}
		h := happenings.Happening{
			Title: title, Description: strings.TrimSpace(entry.Description),
			Venue: strings.TrimSpace(entry.Venue), District: strings.TrimSpace(entry.District),
			Announced: happenings.Announcement{Headline: strings.TrimSpace(entry.Headline), DateText: strings.TrimSpace(entry.DateText), Period: period},
		}
		h.When, err = happenings.Check(happenings.Claim{Quote: entry.DateText, Dates: entry.Dates, From: entry.From, Until: entry.Until}, markdown, period)
		if err != nil {
			unclear++
			slog.Warn("articleindex: Happening is date unclear", "component", "articleindex", "issue_id", issue.ID,
				"title", title, "date_text", entry.DateText, "reason", err)
		} else {
			h.Time = happenings.Clock(entry.Time)
		}
		if link := strings.TrimSpace(entry.Link); link != "" {
			if inIssue(link, markdown, content) && stories.NormalizeLink(link) != "" {
				h.URL = link
			} else {
				slog.Warn("articleindex: Happening link is not in the issue, dropped", "component", "articleindex", "issue_id", issue.ID, "link", link)
			}
		}
		out = append(out, h)
	}
	if len(out) == 0 {
		return fail(fmt.Errorf("listings extract found no entries"))
	}
	s.resolveLinks(ctx, out)

	if err := s.listings.store.SaveHappenings(ctx, issue.ID, out); err != nil {
		return fail(fmt.Errorf("save happenings: %w", err))
	}
	output, _ := json.Marshal(map[string]any{"happenings": len(out), "date_unclear": unclear})
	span.SetAttributes(attribute.String(telemetry.AttrObsOutput, string(output)))
	slog.Info("articleindex: Listings issue read", "component", "articleindex", "issue_id", issue.ID,
		"happenings", len(out), "date_unclear", unclear)
	issue.Status = Complete
	return issue, nil
}

const (
	// resolveBudget bounds following all of an issue's links, and
	// resolveConcurrency how many at once.
	resolveBudget      = 30 * time.Second
	resolveConcurrency = 4
)

// resolveLinks replaces each link by the address it leads to, without
// tracking parameters. A link that cannot be followed stays as the issue
// has it.
func (s *Service) resolveLinks(ctx context.Context, found []happenings.Happening) {
	ctx, cancel := context.WithTimeout(ctx, resolveBudget)
	defer cancel()
	slots := make(chan struct{}, resolveConcurrency)
	var wg sync.WaitGroup
	for i := range found {
		if found[i].URL == "" {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func(h *happenings.Happening) {
			defer func() { <-slots; wg.Done() }()
			final, err := s.listings.links.Resolve(ctx, h.URL)
			if err != nil {
				slog.Warn("articleindex: Happening link could not be followed, keeping the issue's", "component", "articleindex", "title", h.Title, "err", err)
				return
			}
			if final = stories.NormalizeLink(final); final != "" {
				h.URL = final
			}
		}(&found[i])
	}
	wg.Wait()
}
