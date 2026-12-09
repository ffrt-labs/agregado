package writeups

import (
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"

	"github.com/felipeafreitas/agregado/internal/ingestion/fetch"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// Where an Article's content came from.
const (
	FromFetch    = "fetch"    // its canonical page, read as Enrichment does
	FromMiniflux = "miniflux" // Miniflux's entry, the sole content store (ADR-0006)
	FromSummary  = "summary"  // its stored Summary's claims: nothing else could be read
)

// maxImagesPerArticle bounds the images offered to the model per Article.
const maxImagesPerArticle = 3

// Fetcher reads a page as Markdown (internal/ingestion/fetch).
type Fetcher interface {
	Fetch(ctx context.Context, url string) (fetch.Result, error)
}

// Entries reads a Miniflux entry's content (HTML).
type Entries interface {
	EntryContent(ctx context.Context, id int64) (string, error)
}

// Content is one Article's text for one build, never stored.
type Content struct {
	Text   string
	From   string
	Images []Picture
}

// Picture is an image found in an Article's content.
type Picture struct{ URL, Alt string }

// Reader reads a member Article's content at build time (#256):
//   - a Roundup item: its Summary, since its content is the newsletter's
//     blurb and the issue it came from is not stored;
//   - a Bridge permalink (an email-only Article): Miniflux's entry, never a
//     fetch of the permalink (n8n/README.md);
//   - any other Article: its canonical page, as Enrichment reads it, then
//     Miniflux's entry when the page cannot be read.
//
// When none can be read, the Article's Summary claims stand in. Entries and
// BridgeOrigin are optional.
type Reader struct {
	Fetcher      Fetcher
	Entries      Entries
	BridgeOrigin string
}

func (r Reader) Read(ctx context.Context, m stories.Member) Content {
	if m.SourceType != sources.Roundup {
		if !r.isPermalink(m.CanonicalURL) && r.Fetcher != nil {
			result, err := r.Fetcher.Fetch(ctx, m.CanonicalURL)
			if text := strings.TrimSpace(result.Markdown); err == nil && text != "" {
				return Content{Text: text, From: FromFetch, Images: pictures(text)}
			}
		}
		if r.Entries != nil && m.EntryID > 0 {
			html, err := r.Entries.EntryContent(ctx, m.EntryID)
			if err == nil {
				if text, cerr := htmltomarkdown.ConvertString(html); cerr == nil && strings.TrimSpace(text) != "" {
					text = strings.TrimSpace(text)
					return Content{Text: text, From: FromMiniflux, Images: pictures(text)}
				}
			} else {
				slog.Warn("writeups: reading the Miniflux entry failed", "component", "writeups", "article_id", m.ArticleID, "entry_id", m.EntryID, "err", err)
			}
		}
	}
	return Content{Text: summaryText(m.Summary), From: FromSummary}
}

func (r Reader) isPermalink(url string) bool {
	origin := strings.TrimRight(r.BridgeOrigin, "/")
	return origin != "" && strings.HasPrefix(url, origin+"/p/")
}

var imageRe = regexp.MustCompile(`!\[([^\]]*)\]\((https?://[^\s)]+)`)

// pictures are the http(s) images in Markdown, at most a few, no repeats.
func pictures(markdown string) []Picture {
	var out []Picture
	seen := map[string]bool{}
	for _, m := range imageRe.FindAllStringSubmatch(markdown, -1) {
		if seen[m[2]] || len(out) == maxImagesPerArticle {
			continue
		}
		seen[m[2]] = true
		out = append(out, Picture{URL: m[2], Alt: strings.TrimSpace(m[1])})
	}
	return out
}

// summaryText is a stored Summary's claims, one per line, or the Summary as
// it is when it is a plain-text lead extract.
func summaryText(summary string) string {
	var parsed struct {
		Claims []string `json:"claims"`
	}
	body := strings.TrimSpace(summary)
	if err := json.Unmarshal([]byte(body), &parsed); err == nil && len(parsed.Claims) > 0 {
		return strings.Join(parsed.Claims, "\n")
	}
	return body
}
