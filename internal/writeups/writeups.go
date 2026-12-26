// Package writeups writes each Story's Write-up for an Edition (#256,
// CONTEXT.md: Write-up, Edition): a cited summary, highlights and the
// optional sections the Articles support, drawn from the member Articles'
// content. The content is read at build time and never stored (ADR-0006);
// the Write-up is derived, so it is, frozen with the Edition. Like the
// Summary it holds no "why it matters", action items or Q&A (ADR-0009).
package writeups

import (
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/felipeafreitas/agregado/internal/stories"
)

// A Write-up has MinHighlights to MaxHighlights titled highlights (#256).
const (
	MinHighlights = 3
	MaxHighlights = 5
)

// MaxQuoteWords keeps the quote short: ADR-0006 allows a short attributed
// quote, never a passage of the Article.
const MaxQuoteWords = 60

// Story is a Story as the Edition is built: its id and its members now.
type Story struct {
	ID      string
	Members []stories.Member
	// SeenOn is the date of the latest earlier Digest that showed the
	// Story, zero for none.
	SeenOn time.Time
}

// WriteUp is one Story's Write-up for one Edition. Every citation is the id
// of an Article in Sources, the Story's members when it was written. An
// optional section is nil when the Articles did not support it.
type WriteUp struct {
	StoryID string `json:"story_id"`
	// Summary is 2–3 paragraphs, each a list of cited claims.
	Summary      [][]Claim   `json:"summary"`
	Highlights   []Highlight `json:"highlights,omitempty"`
	Quote        *Quote      `json:"quote,omitempty"`
	Perspectives []Claim     `json:"perspectives,omitempty"`
	Timeline     []Event     `json:"timeline,omitempty"`
	Images       []Image     `json:"images,omitempty"`
	// Sources are the Story's member Articles frozen for this Edition:
	// membership can grow after the build, the Write-up does not.
	Sources []Source `json:"sources"`
	// UpdateTo is the earlier Story this one continues in its Thread and
	// the Edition whose Write-up it was written from (#257); nil for none.
	UpdateTo *ThreadLink `json:"update_to,omitempty"`
}

// ThreadLink names an earlier Story's page in a past Edition.
type ThreadLink struct {
	StoryID string `json:"story_id"`
	// Date is the Edition's date, YYYY-MM-DD.
	Date string `json:"date"`
}

// Previous is what the reader already knows: a Write-up of an earlier
// Edition. It is the Story's own when an earlier Digest showed the Story
// (StoryID is then its own id), else that of the earlier Story it continues in
// its Thread (#257, CONTEXT.md: Thread), from that Story's last Edition.
type Previous struct {
	StoryID string
	Date    time.Time
	WriteUp WriteUp
}

// Claim is one sentence or more and the Articles it came from.
type Claim struct {
	Text  string   `json:"text"`
	Cites []string `json:"cites"`
}

type Highlight struct {
	Title string   `json:"title"`
	Text  string   `json:"text"`
	Cites []string `json:"cites"`
}

// Quote is verbatim from its Article, attributed to its speaker and linked
// to the Article.
type Quote struct {
	Text      string `json:"text"`
	Speaker   string `json:"speaker"`
	ArticleID string `json:"article_id"`
	Source    string `json:"source"`
}

// Event is one dated development.
type Event struct {
	Date  string   `json:"date"`
	Text  string   `json:"text"`
	Cites []string `json:"cites"`
}

// Image is one of an Article's own images, credited to its Source.
type Image struct {
	URL       string `json:"url"`
	Alt       string `json:"alt"`
	ArticleID string `json:"article_id"`
	Credit    string `json:"credit"`
}

// Source is one member Article: no content, only what links to it.
type Source struct {
	ArticleID    string `json:"article_id"`
	SourceTitle  string `json:"source_title"`
	Title        string `json:"title"`
	CanonicalURL string `json:"canonical_url"`
}

// Lede is the summary's first sentence: the Story's line in the email.
func (w WriteUp) Lede() string {
	for _, paragraph := range w.Summary {
		for _, c := range paragraph {
			if text := strings.TrimSpace(c.Text); text != "" {
				return firstSentence(text)
			}
		}
	}
	return ""
}

// firstSentence cuts text after its first sentence end followed by a space
// and a capital letter, so "U.S. officials" and "3.5%" stay whole.
func firstSentence(text string) string {
	runes := []rune(text)
	for i := 0; i+2 < len(runes); i++ {
		if strings.ContainsRune(".!?", runes[i]) && unicode.IsSpace(runes[i+1]) && unicode.IsUpper(runes[i+2]) {
			if i >= 1 && unicode.IsUpper(runes[i-1]) && (i < 2 || !unicode.IsLetter(runes[i-2])) {
				continue // an initial: "U.S. Senate", "J. Smith"
			}
			return string(runes[:i+1])
		}
	}
	return text
}

// Citations are every Article id the Write-up cites, in order, repeated.
func (w WriteUp) Citations() []string {
	var out []string
	for _, p := range w.Summary {
		for _, c := range p {
			out = append(out, c.Cites...)
		}
	}
	for _, h := range w.Highlights {
		out = append(out, h.Cites...)
	}
	if w.Quote != nil {
		out = append(out, w.Quote.ArticleID)
	}
	for _, c := range w.Perspectives {
		out = append(out, c.Cites...)
	}
	for _, e := range w.Timeline {
		out = append(out, e.Cites...)
	}
	for _, i := range w.Images {
		out = append(out, i.ArticleID)
	}
	return out
}

// ErrNoSummary is a draft with no cited claim left: not a Write-up.
var ErrNoSummary = errors.New("write-up: no cited summary claim")

// ErrTooFewHighlights is a draft with fewer than MinHighlights titled,
// cited highlights left.
var ErrTooFewHighlights = errors.New("write-up: fewer than 3 cited highlights")
