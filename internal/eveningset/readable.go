package eveningset

import (
	"html/template"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
)

// wordsPerMinute is a usual pace for prose on a screen.
const wordsPerMinute = 220

// Copy is a Bookmark's readable copy, safe to show. The zero Copy is none.
type Copy struct {
	HTML template.HTML
	// Minutes is the reading time, at least 1.
	Minutes int
	// Failed: there may be one, but Karakeep could not give it just now.
	Failed bool
}

// allowlist is what survives of someone else's page: tags that shape text,
// with no attribute but a link's href, to http and https only. Images go too:
// they tell their host when the page is read, and do not work offline.
var allowlist = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "hr", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "dl", "dt", "dd",
		"blockquote", "pre", "code", "em", "strong", "b", "i", "s", "sub", "sup", "div",
		"table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption")
	p.AllowAttrs("href").OnElements("a")
	p.AllowURLSchemes("http", "https")
	p.RequireParseableURLs(true)
	p.AllowRelativeURLs(false)
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true) // adds noopener
	// Dropped with what is in them, where that is not reading text.
	p.SkipElementsContent("svg", "math", "template", "button", "select", "textarea", "video", "audio", "canvas", "figcaption")
	return p
}()

// blocks are the containers that become a plain div, so the words of two of
// them don't run together.
const blocks = "article, section, main, header, footer, aside, figure, address, center"

// belowTitle puts a copy's own h1 under the item's title. It is safe on the
// sanitiser's output, where a tag has no attributes and "<" in text is escaped.
var belowTitle = strings.NewReplacer("<h1>", "<h2>", "</h1>", "</h2>")

// Readable makes a copy from Karakeep safe to put in a page. It is the only
// place where someone else's HTML becomes template.HTML. original is the
// Bookmark's URL, which relative links lead from.
func Readable(untrusted, original string) Copy {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(untrusted))
	if err != nil {
		return Copy{}
	}
	doc.Find(blocks).Each(func(_ int, s *goquery.Selection) {
		for _, n := range s.Nodes {
			n.Data, n.DataAtom = "div", 0
		}
	})
	if base, err := url.Parse(original); err == nil && base.IsAbs() {
		doc.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
			href, _ := s.Attr("href")
			if u, err := base.Parse(strings.TrimSpace(href)); err == nil {
				s.SetAttr("href", u.String())
			}
		})
	}
	page, err := doc.Find("body").Html()
	if err != nil {
		return Copy{}
	}
	// Last, so nothing done above can undo it.
	clean := allowlist.Sanitize(page)
	words := countWords(clean)
	if words == 0 {
		return Copy{}
	}
	return Copy{HTML: template.HTML(belowTitle.Replace(clean)), Minutes: (words + wordsPerMinute - 1) / wordsPerMinute}
}

// text is the plain text of HTML, for counting and for the matching prompt.
func text(page string) string {
	var b strings.Builder
	for z := html.NewTokenizer(strings.NewReader(page)); ; {
		switch z.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " ")
		case html.TextToken:
			b.Write(z.Text())
			b.WriteByte(' ')
		}
	}
}

func countWords(page string) int { return len(strings.Fields(text(page))) }
