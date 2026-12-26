package writeups

import (
	"regexp"
	"strings"
)

// Input is what the write_up call reads: each member Article under a short
// ref ("A1"), and the Articles' own images under refs ("I1"). Refs keep
// the model from copying, or inventing, Article ids.
type Input struct {
	Articles []InputArticle
	Images   []InputImage
	// Previous is the Write-up the reader already read, of this Story or of
	// the one it continues, nil for none: the Write-up then opens with what
	// is new since it (#257).
	Previous *Previous
	// Joined are the refs of the Articles that joined since Previous, set
	// only when Previous is this Story's own Write-up.
	Joined []string
}

type InputArticle struct {
	Ref, ArticleID, Source, Title, Published string
	// Content is the Article's text, read for this build only; the Summary's
	// claims when the content could not be read.
	Content string
}

type InputImage struct {
	Ref, ArticleRef, URL, Alt string
}

// Draft is the write_up call's answer, in refs, before Validate.
type Draft struct {
	Summary      [][]DraftClaim   `json:"summary"`
	Highlights   []DraftHighlight `json:"highlights"`
	Quote        *DraftQuote      `json:"quote"`
	Perspectives []DraftCited     `json:"perspectives"`
	Timeline     []DraftEvent     `json:"timeline"`
	Images       []string         `json:"images"`
}

type DraftClaim struct {
	Text  string   `json:"text"`
	Cites []string `json:"cites"`
}

type DraftCited = DraftClaim

type DraftHighlight struct {
	Title string   `json:"title"`
	Text  string   `json:"text"`
	Cites []string `json:"cites"`
}

type DraftQuote struct {
	Text    string `json:"text"`
	Speaker string `json:"speaker"`
	Article string `json:"article"`
}

type DraftEvent struct {
	Date  string   `json:"date"`
	Text  string   `json:"text"`
	Cites []string `json:"cites"`
}

// Validate turns the model's draft into a Write-up the reader can trust:
// citations are mapped from refs to the Story's Article ids and an
// unresolvable one is dropped, a claim left with none is dropped, and an
// optional section the Articles do not support is left out (nil). A quote
// must be short and appear verbatim in its Article's content; perspectives need two
// Sources, a timeline two dated developments; images come only from the
// list the model was given. A draft with no cited summary claim is
// ErrNoSummary, one with fewer than MinHighlights highlights left is
// ErrTooFewHighlights. The summary's paragraph count is only asked for in
// the prompt: a one-paragraph summary is still a Write-up.
func Validate(story Story, in Input, d Draft) (WriteUp, error) {
	refs := map[string]InputArticle{}
	for _, a := range in.Articles {
		refs[a.Ref] = a
	}
	members := map[string]bool{}
	sourceOf := map[string]string{}
	w := WriteUp{StoryID: story.ID}
	for _, m := range story.Members {
		members[m.ArticleID] = true
		key := m.SourceID
		if key == "" {
			key = m.SourceTitle
		}
		sourceOf[m.ArticleID] = key
		w.Sources = append(w.Sources, Source{ArticleID: m.ArticleID, SourceTitle: m.SourceTitle, Title: m.Title, CanonicalURL: m.CanonicalURL})
	}
	resolve := func(cites []string) []string {
		var out []string
		seen := map[string]bool{}
		for _, ref := range cites {
			a, ok := refs[strings.TrimSpace(ref)]
			if ok && members[a.ArticleID] && !seen[a.ArticleID] {
				seen[a.ArticleID] = true
				out = append(out, a.ArticleID)
			}
		}
		return out
	}
	claim := func(text string, cites []string) (Claim, bool) {
		text = stripRefs(text)
		ids := resolve(cites)
		return Claim{Text: text, Cites: ids}, text != "" && len(ids) > 0
	}

	for _, p := range d.Summary {
		var paragraph []Claim
		for _, c := range p {
			if kept, ok := claim(c.Text, c.Cites); ok {
				paragraph = append(paragraph, kept)
			}
		}
		if len(paragraph) > 0 {
			w.Summary = append(w.Summary, paragraph)
		}
	}
	if len(w.Summary) == 0 {
		return WriteUp{}, ErrNoSummary
	}

	for _, h := range d.Highlights {
		title := strings.TrimSpace(h.Title)
		if kept, ok := claim(h.Text, h.Cites); ok && title != "" && len(w.Highlights) < MaxHighlights {
			w.Highlights = append(w.Highlights, Highlight{Title: title, Text: kept.Text, Cites: kept.Cites})
		}
	}
	if len(w.Highlights) < MinHighlights {
		return WriteUp{}, ErrTooFewHighlights
	}

	if q := d.Quote; q != nil {
		a, ok := refs[strings.TrimSpace(q.Article)]
		text, speaker := strings.TrimSpace(q.Text), strings.TrimSpace(q.Speaker)
		if ok && members[a.ArticleID] && text != "" && speaker != "" &&
			len(strings.Fields(text)) <= MaxQuoteWords && verbatim(text, a.Content) {
			w.Quote = &Quote{Text: strings.Trim(text, `"“”„«» `), Speaker: speaker, ArticleID: a.ArticleID, Source: a.Source}
		}
	}

	var perspectives []Claim
	views := map[string]bool{}
	for _, p := range d.Perspectives {
		if kept, ok := claim(p.Text, p.Cites); ok {
			perspectives = append(perspectives, kept)
			for _, id := range kept.Cites {
				views[sourceOf[id]] = true
			}
		}
	}
	if len(perspectives) >= 2 && len(views) >= 2 {
		w.Perspectives = perspectives
	}

	var timeline []Event
	for _, e := range d.Timeline {
		date := strings.TrimSpace(e.Date)
		if kept, ok := claim(e.Text, e.Cites); ok && date != "" {
			timeline = append(timeline, Event{Date: date, Text: kept.Text, Cites: kept.Cites})
		}
	}
	if len(timeline) >= 2 {
		w.Timeline = timeline
	}

	images := map[string]InputImage{}
	for _, i := range in.Images {
		images[i.Ref] = i
	}
	seen := map[string]bool{}
	for _, ref := range d.Images {
		img, ok := images[strings.TrimSpace(ref)]
		a, found := refs[img.ArticleRef]
		if !ok || !found || !members[a.ArticleID] || seen[img.URL] {
			continue
		}
		seen[img.URL] = true
		w.Images = append(w.Images, Image{URL: img.URL, Alt: img.Alt, ArticleID: a.ArticleID, Credit: a.Source})
	}
	return w, nil
}

// inlineRefRe matches refs the model wrote into a claim's text, "[A1]",
// "[A1, A2]" or "(A2)", with the space before them. They belong in cites only:
// the reader sees the resolved citations, so inline markers are noise.
var inlineRefRe = regexp.MustCompile(`\s*[\[(]\s*A\d+(?:\s*[,;]\s*A\d+)*\s*[\])]`)

// stripRefs is text without inline refs, trimmed.
func stripRefs(text string) string {
	return strings.TrimSpace(inlineRefRe.ReplaceAllString(text, ""))
}

// verbatim reports whether quote appears in content, ignoring surrounding
// quotation marks, whitespace differences and typographic quotes.
func verbatim(quote, content string) bool {
	q := normalize(strings.Trim(quote, `"“”„«» `))
	return len(q) > 0 && strings.Contains(normalize(content), q)
}

var quoteMarks = strings.NewReplacer("“", `"`, "”", `"`, "„", `"`, "’", "'", "‘", "'", "«", `"`, "»", `"`)

func normalize(s string) string {
	return strings.Join(strings.Fields(quoteMarks.Replace(s)), " ")
}
