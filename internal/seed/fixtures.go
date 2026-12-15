package seed

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/felipeafreitas/agregado/internal/ingestion/email"
	"github.com/felipeafreitas/agregado/internal/sources"
)

// LinkOrigin replaces the scheme and host of every seeded URL. Port 9
// (discard) on loopback refuses at once, so a fetch of a seeded Article (by
// Enrichment or a Write-up) fails on the machine and falls back to the
// content seed sent, with no DNS lookup and no outbound request.
const LinkOrigin = "http://127.0.0.1:9"

// newsletterSourceBase numbers the newsletter Sources, one per fixture file,
// and newsletterEntryBase their entries; both stay clear of feeds.json.
const (
	newsletterSourceBase = 9100
	newsletterEntryBase  = 991000
)

//go:embed fixtures/feeds.json
var fixtures embed.FS

// Source is a seeded Source and its type.
type Source struct {
	ID    string       `json:"id"`
	Title string       `json:"title"`
	Type  sources.Type `json:"type"`
}

// Entry is one Reader entry as n8n would hand it to the enrich endpoint:
// Content goes as bridge_content, so Enrichment never fetches. Vote is the
// feedback vote cast on its Article afterwards ("up", "down" or "").
type Entry struct {
	EntryID  int64  `json:"entry_id"`
	SourceID string `json:"source_id"`
	URL      string `json:"url"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	Content  string `json:"content"`
	Vote     string `json:"vote"`
}

// Set is everything one seed run sends.
type Set struct {
	Sources []Source `json:"sources"`
	Entries []Entry  `json:"entries"`
}

func (s Set) typeOf(sourceID string) sources.Type {
	for _, src := range s.Sources {
		if src.ID == sourceID {
			return src.Type
		}
	}
	return ""
}

// Load reads the feed-style fixtures and every newsletter fixture in dir
// (internal/ingestion/email/testdata/newsletters), each newsletter its own
// Voice Source, and moves every URL onto LinkOrigin.
func Load(dir string) (Set, error) {
	raw, err := fixtures.ReadFile("fixtures/feeds.json")
	if err != nil {
		return Set{}, err
	}
	var set Set
	if err := json.Unmarshal(raw, &set); err != nil {
		return Set{}, fmt.Errorf("feeds.json: %w", err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return Set{}, err
	}
	if len(files) == 0 {
		return Set{}, fmt.Errorf("no newsletter fixtures in %s", dir)
	}
	sort.Strings(files)
	parser := email.NewParser()
	for i, file := range files {
		var payload email.Payload
		body, err := os.ReadFile(file)
		if err == nil {
			err = json.Unmarshal(body, &payload)
		}
		if err != nil {
			return Set{}, fmt.Errorf("%s: %w", file, err)
		}
		article, sender, err := parser.Parse(payload)
		if err != nil {
			return Set{}, fmt.Errorf("%s: %w", file, err)
		}
		sourceID := strconv.Itoa(newsletterSourceBase + i + 1)
		set.Sources = append(set.Sources, Source{ID: sourceID, Title: sender.Name, Type: sources.Voice})
		// A newsletter with no web home is an email-only Article, reached
		// through its Bridge permalink.
		home := "https://bridge.example.com/p/" + strings.TrimSuffix(filepath.Base(file), ".json")
		if article.CanonicalURL != nil {
			home = *article.CanonicalURL
		}
		content := ""
		if article.Content != nil {
			content = *article.Content
		}
		set.Entries = append(set.Entries, Entry{
			EntryID: int64(newsletterEntryBase + i + 1), SourceID: sourceID, URL: home,
			Title: article.Title, Author: sender.Name, Content: content,
		})
	}
	for i, e := range set.Entries {
		set.Entries[i].URL = local(e.URL)
		set.Entries[i].Content = links.ReplaceAllStringFunc(e.Content, local)
	}
	return set, nil
}

var links = regexp.MustCompile(`https?://[^\s)\]"'<>]+`)

// local moves a URL onto LinkOrigin, keeping its host as the first path
// segment so seeded Articles stay distinct and readable, and the PWA still
// names their Outlet (digestartifact.Host) rather than 127.0.0.1.
func local(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return LinkOrigin + "/invalid"
	}
	out := LinkOrigin + "/" + u.Host + u.EscapedPath()
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out
}
