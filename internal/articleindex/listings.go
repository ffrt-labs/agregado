package articleindex

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/felipeafreitas/agregado/internal/evidence"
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
	// Overlapping are the stored Happenings on at some time from from to
	// until, never those date unclear.
	Overlapping(ctx context.Context, from, until time.Time) ([]happenings.Stored, error)
	// SaveHappenings stores what one issue announced and completes the
	// issue, both or neither. One with an ID replaces that stored Happening
	// and adds the issue to those announcing it.
	SaveHappenings(ctx context.Context, issueID string, found []happenings.Happening) error
}

// HappeningJudge confirms with one model call that entry is a stored
// Happening announced again.
type HappeningJudge interface {
	SameHappening(ctx context.Context, stored happenings.Stored, entry happenings.Happening) (bool, error)
}

// LinkResolver follows a link to its final address (internal/ingestion/fetch).
type LinkResolver interface {
	Resolve(ctx context.Context, link string) (string, error)
}

type listingsDeps struct {
	extractor ListingsExtractor
	store     HappeningStore
	judge     HappeningJudge
	links     LinkResolver
	// saving is held from matching an issue until it is saved: two issues
	// arriving together must find each other's Happenings.
	saving sync.Mutex
}

// WithListings turns the issues of Sources typed Listings into Happenings.
// Without it such an issue is one Article.
func WithListings(types SourceTypes, extractor ListingsExtractor, store HappeningStore, judge HappeningJudge, links LinkResolver) Option {
	return func(s *Service) {
		s.types, s.listings = types, &listingsDeps{extractor: extractor, store: store, judge: judge, links: links}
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

	out, unclear := checkEntries(issue.ID, found.Entries, period, markdown, content)
	if len(out) == 0 {
		return fail(unusable("listings extract found no entries"))
	}
	s.resolveLinks(ctx, out)
	for i := range out {
		out[i].Announced.URL = out[i].URL
	}

	s.listings.saving.Lock()
	defer s.listings.saving.Unlock()
	matched := s.matchStored(ctx, issue.ID, out)
	if err := s.listings.store.SaveHappenings(ctx, issue.ID, out); err != nil {
		return fail(fmt.Errorf("save happenings: %w", err))
	}
	output, _ := json.Marshal(map[string]any{"happenings": len(out), "date_unclear": unclear, "matched": matched})
	span.SetAttributes(attribute.String(telemetry.AttrObsOutput, string(output)))
	slog.Info("articleindex: Listings issue read", "component", "articleindex", "issue_id", issue.ID,
		"happenings", len(out), "date_unclear", unclear, "matched", matched)
	issue.Status = Complete
	return issue, nil
}

// checkEntries turns the entries the model read into Happenings, and counts
// those date unclear. Dates are checked against the issue and its period, and
// a link the issue does not have is dropped. An entry with no name is nothing.
func checkEntries(issueID string, entries []ListingsEntry, period happenings.Period, markdown, content string) (out []happenings.Happening, unclear int) {
	for _, entry := range entries {
		title := cmp.Or(strings.TrimSpace(entry.Title), strings.TrimSpace(entry.Headline))
		if title == "" {
			continue
		}
		h := happenings.Happening{
			Title: title, Description: strings.TrimSpace(entry.Description),
			Venue: strings.TrimSpace(entry.Venue), District: strings.TrimSpace(entry.District),
			Announced: happenings.Announcement{Headline: strings.TrimSpace(entry.Headline), DateText: strings.TrimSpace(entry.DateText), Period: period},
		}
		when, err := happenings.Check(happenings.Claim{Quote: entry.DateText, Dates: entry.Dates, From: entry.From, Until: entry.Until}, markdown, period)
		if err != nil {
			unclear++
			slog.Warn("articleindex: Happening is date unclear", "component", "articleindex", "issue_id", issueID,
				"title", title, "date_text", entry.DateText, "reason", err)
		} else {
			h.When, h.Time = when, happenings.Clock(entry.Time)
		}
		if link := strings.TrimSpace(entry.Link); link != "" {
			if inIssue(link, markdown, content) && stories.NormalizeLink(link) != "" {
				h.URL = link
			} else {
				slog.Warn("articleindex: Happening link is not in the issue, dropped", "component", "articleindex", "issue_id", issueID, "link", link)
			}
		}
		out = append(out, h)
	}
	return out, unclear
}

// matchBudget bounds an issue's happening_match calls. Entries not reached
// in time are stored as new.
const matchBudget = time.Minute

// matchStored merges each entry that a stored Happening already is into it,
// and counts them. The entries are not compared with each other, and a stored
// Happening is taken by one of them at most: an issue lists a thing once.
// Whatever fails keeps both, since a duplicate is better than a lost
// Happening.
func (s *Service) matchStored(ctx context.Context, issueID string, found []happenings.Happening) (matched int) {
	var from, until time.Time
	for _, h := range found {
		if h.When.Unclear() {
			continue
		}
		if from.IsZero() || h.When.Start.Before(from) {
			from = h.When.Start
		}
		if h.When.End.After(until) {
			until = h.When.End
		}
	}
	if from.IsZero() {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, matchBudget)
	defer cancel()
	stored, err := s.listings.store.Overlapping(ctx, from, until)
	if err != nil {
		slog.Warn("articleindex: stored Happenings could not be read to match, keeping both", "component", "articleindex", "issue_id", issueID, "err", err)
		return 0
	}
	for i, entry := range found {
		for _, candidate := range happenings.Candidates(entry, stored) {
			same, err := s.listings.judge.SameHappening(ctx, candidate, entry)
			if err != nil {
				slog.Warn("articleindex: Happening could not be matched, keeping both", "component", "articleindex", "issue_id", issueID,
					"title", entry.Title, "happening_id", candidate.ID, "err", err)
				continue
			}
			if same {
				found[i] = happenings.Merge(candidate, entry)
				stored = slices.DeleteFunc(stored, func(h happenings.Stored) bool { return h.ID == candidate.ID })
				matched++
				slog.Info("articleindex: Happening announced again", "component", "articleindex", "issue_id", issueID,
					"title", entry.Title, "happening_id", candidate.ID)
				break
			}
		}
	}
	return matched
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
			defer evidence.ExitOnPanic(ctx)
			final, err := s.listings.links.Resolve(ctx, h.URL)
			if err != nil {
				slog.Warn("articleindex: Happening link could not be followed, keeping the issue's", "component", "articleindex", "title", h.Title, "err", err)
				return
			}
			h.URL = happenings.CleanLink(final)
		}(&found[i])
	}
	wg.Wait()
}
