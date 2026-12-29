// Package seed fills a local database with realistic data through the real
// ingress, the way n8n does (#271): Articles go to the private enrich
// endpoint, feedback votes to the Digest's vote links, and the Edition is
// built by the private Digest endpoint. Only what no private endpoint takes is
// written straight to the database: Source types, a Goal, and the age of the
// Articles the Edition should pass over.
package seed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/happenings"
	"github.com/felipeafreitas/agregado/internal/sources"
)

// SourceTypes stores a Source's type (storage.SourceTypeRepo). Settings
// can only type a Source Miniflux lists, and the local stack has no
// Miniflux, so seed types them directly.
type SourceTypes interface {
	SetType(ctx context.Context, typed sources.Typed) error
}

// Articles makes a seeded Article, and a Roundup issue's items, look enriched
// earlier (storage.ArticleIndexRepo). The endpoint stamps them with the present.
type Articles interface {
	Backdate(ctx context.Context, articleID string, by time.Duration) error
}

// Goals are the reader's Goals (storage.GoalRepo), which only Settings writes.
type Goals interface {
	Goals(ctx context.Context) (goals.List, error)
	Add(ctx context.Context, text goals.Text, active bool) (goals.Goal, error)
}

// Goal is stored, active, when there is none: a Bookmark of cmd/fake-karakeep
// and a Discovery fit it.
var Goal = goals.Text{Title: "Bake sourdough", Why: "For the weekends"}

// Seeder posts a Set to a local Agregado. CheckLocal must pass first.
type Seeder struct {
	BaseURL string // the local Agregado, e.g. http://localhost:8080
	Secret  string // ENRICHMENT_SECRET
	HTTP    *http.Client
	Sources SourceTypes
	// Articles and Goals are written straight to the database too.
	Articles Articles
	Goals    Goals
	// Today is the Edition's date (UTC).
	Today time.Time
}

// Report is what one run did. A second run reports every Article as
// Existing and EditionCreated false.
type Report struct {
	Sources, Created, Existing, Votes int
	ProfileStored                     bool
	Edition                           string
	EditionCreated                    bool
	Selected                          int
}

// Profile is the preference profile seed stores when there is none, so
// Enrichment has something to score against.
const Profile = `# PREFERENCES

## Topics I want
- European politics and energy policy
- Central banks and the economy
- Databases, Go and practical software engineering

## Topics I skip
- Celebrity news
- Sports results

## Sources I trust
- Deutsche Welle
- Simon's Weblog

## Kinds of articles I skip
- Listicles
- Press releases rewritten as news
`

// Run seeds set in order: Source types, the profile and a Goal (only when none
// is stored), every Entry, the feedback votes, then today's Edition. Each step
// is idempotent on the server, so running it again duplicates nothing.
func (s Seeder) Run(ctx context.Context, set Set) (Report, error) {
	var report Report
	for _, src := range set.Sources {
		if err := s.Sources.SetType(ctx, sources.Typed{ID: src.ID, Type: src.Type, Title: src.Title}); err != nil {
			return report, fmt.Errorf("type Source %s: %w", src.ID, err)
		}
		report.Sources++
	}

	stored, err := s.storeProfile(ctx)
	if err != nil {
		return report, err
	}
	report.ProfileStored = stored
	existing, err := s.Goals.Goals(ctx)
	if err != nil {
		return report, fmt.Errorf("read the Goals: %w", err)
	}
	if len(existing) == 0 {
		if _, err := s.Goals.Add(ctx, Goal, true); err != nil {
			return report, fmt.Errorf("store a Goal: %w", err)
		}
	}

	ids := make([]string, len(set.Entries))
	for i, e := range set.Entries {
		age := time.Duration(e.AgeDays) * 24 * time.Hour
		published := s.Today.Add(-time.Duration(i+1)*time.Hour - age)
		var out struct {
			ID      string `json:"id"`
			Status  string `json:"status"`
			Created bool   `json:"created"`
		}
		err := s.do(ctx, http.MethodPost, "/api/private/articles/enrich", articleindex.Request{
			MinifluxEntryID: e.EntryID, SourceID: e.SourceID, CanonicalURL: e.URL, Title: e.Title,
			Author: e.Author, PublishedAt: &published, BridgeContent: fillDays(e.Content, s.Today),
		}, &out)
		if err != nil {
			return report, fmt.Errorf("enrich %q: %w", e.Title, err)
		}
		if out.Created {
			report.Created++
			if age > 0 {
				if err := s.Articles.Backdate(ctx, out.ID, age); err != nil {
					return report, fmt.Errorf("backdate %q: %w", e.Title, err)
				}
			}
		} else {
			report.Existing++
		}
		ids[i] = out.ID
	}

	for i, e := range set.Entries {
		if e.Vote == "" {
			continue
		}
		if err := s.do(ctx, http.MethodGet, "/f/"+url.PathEscape(ids[i])+"/"+e.Vote, nil, nil); err != nil {
			return report, fmt.Errorf("vote on %q: %w", e.Title, err)
		}
		report.Votes++
	}

	day := s.Today.UTC().Format("2006-01-02")
	var edition struct{ SelectedCount int }
	status, err := s.call(ctx, http.MethodPost, "/api/private/digests/"+day, nil, &edition)
	if err != nil {
		return report, fmt.Errorf("build the %s Edition: %w", day, err)
	}
	report.Edition, report.EditionCreated, report.Selected = day, status == http.StatusCreated, edition.SelectedCount
	return report, nil
}

// dayRe is a day in a Listings fixture, counted from the seed's: "{+3}".
var dayRe = regexp.MustCompile(`\{([+-]\d+)\}`)

// fillDays writes out content's counted days, so the seeded Happenings are
// ahead whenever the seed runs. They count from Berlin's day, as Coming Up does.
func fillDays(content string, today time.Time) string {
	return dayRe.ReplaceAllStringFunc(content, func(m string) string {
		n, _ := strconv.Atoi(strings.Trim(m, "{}"))
		return happenings.Day(today).AddDate(0, 0, n).Format(time.DateOnly)
	})
}

// storeProfile puts Profile unless a profile is already stored.
func (s Seeder) storeProfile(ctx context.Context) (bool, error) {
	status, err := s.call(ctx, http.MethodGet, "/api/private/preferences", nil, nil)
	if err == nil {
		return false, nil
	}
	if status != http.StatusNotFound {
		return false, fmt.Errorf("read the preference profile: %w", err)
	}
	if err := s.do(ctx, http.MethodPut, "/api/private/preferences", Profile, nil); err != nil {
		return false, fmt.Errorf("store the preference profile: %w", err)
	}
	return true, nil
}

func (s Seeder) do(ctx context.Context, method, path string, body, out any) error {
	_, err := s.call(ctx, method, path, body, out)
	return err
}

// call sends body (JSON, or a string as it is) and decodes a JSON answer
// into out. A status of 300 or more is an error carrying the status.
func (s Seeder) call(ctx context.Context, method, path string, body, out any) (int, error) {
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.BaseURL, "/")+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Enrichment-Secret", s.Secret)
	if _, ok := body.(string); ok {
		req.Header.Set("Content-Type", "text/markdown; charset=utf-8")
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := s.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return resp.StatusCode, fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("%s %s: decode: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}
