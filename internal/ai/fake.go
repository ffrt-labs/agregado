package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// fake is the offline provider (#270): a route naming "fake:<anything>"
// answers every operation from its input alone, with no credentials and no
// network, so dev and test stay off Workers AI's free-tier budget. Its
// answers are deterministic and parse as the real ones must; they carry no
// judgement. It answers from the operation's variables, so a Langfuse-managed
// prompt (whose variables match the in-code default's, or it is not used)
// changes nothing; operations built in Go are read from the user message.
type fake struct{}

// fakeDimensions is the length of a fake embedding.
const fakeDimensions = 256

// fakeSimilar is the token overlap (Jaccard) above which the fake judges
// two reports one event, one Story a continuation of another, or two
// Listings entries one Happening.
const fakeSimilar = 0.5

func (fake) chat(_ context.Context, _ string, call Call, req ChatRequest) (string, usage, error) {
	v := call.Vars
	switch call.Operation {
	case OpArticleSummary:
		return fakeSummary(v["title"], v["content"]), usage{}, nil
	case OpCategorize:
		return fakeCategory(v["title"], v["allowed_slugs"]), usage{}, nil
	case OpPreferenceScore:
		return fmt.Sprintf(`{"score":%d,"skipped":false}`, fakeScore(v["title"])), usage{}, nil
	case OpScore:
		return fmt.Sprint(fakeScore(field(req.User, "Title: "))), usage{}, nil
	case OpDigestSelect:
		return fakeSelect(v["candidates"])
	case OpStoryMatch:
		return fmt.Sprintf(`{"story_event":"fake","article_event":"fake","belongs":%t}`, fakeStoryMatch(v["article_title"]+" "+v["article_summary"], v["story_articles"])), usage{}, nil
	case OpContinuation:
		return yesOrNo(similar(v["earlier_title"]+" "+v["earlier_summary"], v["newer_title"]+" "+v["newer_summary"])), usage{}, nil
	case OpRoundupSplit:
		return fakeRoundup(v["content"])
	case OpListingsExtract:
		return fakeListings(v["published"], v["content"])
	case OpHappeningMatch:
		return fmt.Sprintf(`{"stored":"fake","new":"fake","same":%t}`, similar(field(v["stored"], "Title: "), field(v["new"], "Title: "))), usage{}, nil
	case OpGoalMatch:
		return fakeGoalMatch(v["goals"], v["title"]+" "+v["extract"]), usage{}, nil
	case OpWriteUp:
		return fakeWriteUp(v["articles"])
	case OpSummarize:
		return "Fake summary: " + oneLine(req.User, 200), usage{}, nil
	case OpDigest:
		return "Fake introduction: " + oneLine(req.User, 200), usage{}, nil
	case OpReason:
		return "Fake reason: " + field(req.User, "Title: ") + ".", usage{}, nil
	case OpPreferenceRegen:
		current, _, _ := strings.Cut(strings.TrimPrefix(req.User, "Current PREFERENCES.md:\n"), "\n\nEvidence, strongest first:\n")
		return current, usage{}, nil
	}
	return "", usage{}, fmt.Errorf("fake: no answer for operation %q", call.Operation)
}

// embed hashes each word of a text into a fixed-length unit vector, so
// texts sharing most words land close together and unrelated ones are
// nearly orthogonal.
func (fake) embed(_ context.Context, _ string, texts []string) ([][]float32, usage, error) {
	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		v := make([]float64, fakeDimensions)
		words := tokens(text)
		if len(words) == 0 {
			v[0] = 1 // the zero vector has no cosine distance
		}
		for _, w := range words {
			h := hash(w)
			sign := 1.0
			if h&(1<<63) != 0 {
				sign = -1
			}
			v[h%fakeDimensions] += sign
		}
		var norm float64
		for _, x := range v {
			norm += x * x
		}
		norm = math.Sqrt(norm)
		out := make([]float32, fakeDimensions)
		for j, x := range v {
			out[j] = float32(x / norm)
		}
		vectors[i] = out
	}
	return vectors, usage{}, nil
}

func hash(s string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64()
}

// tokens are a text's lower-cased words.
func tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// similar reports whether a and b share most of their words.
func similar(a, b string) bool {
	set := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, t := range tokens(s) {
			m[t] = true
		}
		return m
	}
	x, y := set(a), set(b)
	if len(x) == 0 || len(y) == 0 {
		return false
	}
	shared := 0
	for t := range x {
		if y[t] {
			shared++
		}
	}
	return float64(shared)/float64(len(x)+len(y)-shared) >= fakeSimilar
}

// fakeStoryMatch reports whether article is similar to every Article of a
// Story, as StoryMatch lists them.
func fakeStoryMatch(article, story string) bool {
	for _, member := range strings.Split(story, "\n\n") {
		head, summary, _ := strings.Cut(member, "\n")
		_, title, _ := strings.Cut(head, ". ")
		if i := strings.LastIndex(title, " (published "); i >= 0 {
			title = title[:i]
		}
		if !similar(article, title+" "+summary) {
			return false
		}
	}
	return true
}

// fakeGoalWord is how long a word is that makes an article match a Goal.
const fakeGoalWord = 5

// fakeGoalMatch picks the first Goal whose title shares a long word with the
// article.
func fakeGoalMatch(goals, article string) string {
	words := tokens(article)
	for i, line := range strings.Split(goals, "\n") {
		_, title, _ := strings.Cut(line, ". ")
		title, _, _ = strings.Cut(title, " (")
		for _, w := range tokens(title) {
			if len(w) >= fakeGoalWord && slices.Contains(words, w) {
				return fmt.Sprintf(`{"about":"fake","goal":%d}`, i+1)
			}
		}
	}
	return `{"about":"fake","goal":0}`
}

func yesOrNo(yes bool) string {
	if yes {
		return "yes"
	}
	return "no"
}

// fakeScore is a Score of 1 to 5 picked by the title.
func fakeScore(title string) int { return int(hash(title)%5) + 1 }

// fakeCategory picks one of the allowed slugs by the title.
func fakeCategory(title, allowed string) string {
	var slugs []string
	for _, s := range strings.Split(allowed, ",") {
		if s = strings.TrimSpace(s); s != "" {
			slugs = append(slugs, s)
		}
	}
	if len(slugs) == 0 {
		return "other"
	}
	return slugs[hash(title)%uint64(len(slugs))]
}

// fakeSummary is a structured Summary (ADR-0009): the title and the
// content's first sentence as claims, its capitalised words as entities.
func fakeSummary(title, content string) string {
	content = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(content), "[content: partial]"))
	claims := []string{strings.TrimSpace(title)}
	if lead := firstSentence(content); lead != "" {
		claims = append(claims, lead)
	}
	entities := []string{}
	seen := map[string]bool{}
	for _, w := range strings.Fields(title) {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
		if r := []rune(w); len(r) > 1 && unicode.IsUpper(r[0]) && !seen[w] && len(entities) < 6 {
			seen[w] = true
			entities = append(entities, w)
		}
	}
	data, _ := json.Marshal(map[string]any{"kind": "news", "claims": claims, "entities": entities})
	return string(data)
}

func firstSentence(s string) string {
	s = oneLine(s, 300)
	if i := strings.IndexAny(s, ".!?"); i >= 0 {
		s = s[:i+1]
	}
	return strings.TrimSpace(s)
}

// oneLine collapses whitespace and caps s at max runes.
func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

// field is the rest of the line after prefix in a Go-built user message.
func field(user, prefix string) string {
	_, rest, ok := strings.Cut(user, prefix)
	if !ok {
		return ""
	}
	line, _, _ := strings.Cut(rest, "\n")
	return strings.TrimSpace(line)
}

// fakeSelectMax caps the fake Digest selection, as the prompt's editor would.
const fakeSelectMax = 10

// fakeSelect selects the supplied candidates, highest Score first.
func fakeSelect(candidates string) (string, usage, error) {
	var in []struct {
		ID    string
		Score int
	}
	if err := json.Unmarshal([]byte(candidates), &in); err != nil {
		return "", usage{}, fmt.Errorf("fake digest_select: %w", err)
	}
	sort.SliceStable(in, func(i, j int) bool { return in[i].Score > in[j].Score })
	ids := []string{}
	for _, c := range in {
		if len(ids) < fakeSelectMax {
			ids = append(ids, c.ID)
		}
	}
	data, _ := json.Marshal(map[string]any{"article_ids": ids})
	return string(data), usage{}, nil
}

// markdownLinkRe matches a Markdown link, capturing its text and URL.
var markdownLinkRe = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)

// fakeRoundup makes one Roundup item of each Markdown link in the issue.
func fakeRoundup(content string) (string, usage, error) {
	items := []RoundupItem{}
	for _, m := range markdownLinkRe.FindAllStringSubmatch(content, -1) {
		items = append(items, RoundupItem{Title: m[1], Blurb: m[1], LinksTo: m[2]})
	}
	data, err := json.Marshal(map[string]any{"items": items})
	return string(data), usage{}, err
}

// fakeListings makes one entry of each Markdown link in the issue. A link
// followed by "| when | venue | district | description" is that entry (the
// seed's form, #289): when is its days, a range "from to until", or words
// with no date in them, with a start time or none. Any other is on one of
// the successive days of the week from the issue's publication; the link's
// text stands in for the date words, so the dates hold as long as it names
// none.
func fakeListings(published, content string) (string, usage, error) {
	_, day, _ := strings.Cut(published, ", ")
	first, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return "", usage{}, fmt.Errorf("fake listings_extract: %w", err)
	}
	on := func(n int) string { return first.AddDate(0, 0, n%7).Format(time.DateOnly) }
	out := Listings{Period: ListingsPeriod{Start: on(0), End: on(6)}, Entries: []ListingsEntry{}}
	for i, at := range markdownLinkRe.FindAllStringSubmatchIndex(content, -1) {
		title, link := content[at[2]:at[3]], content[at[4]:at[5]]
		entry := ListingsEntry{Title: title, Headline: title, Link: link}
		line, _, _ := strings.Cut(content[at[1]:], "\n")
		if fields, ok := strings.CutPrefix(strings.TrimSpace(line), "|"); ok {
			parts := append(strings.Split(fields, "|"), "", "", "")
			for i, to := range []*string{&entry.DateText, &entry.Venue, &entry.District, &entry.Description} {
				*to = strings.TrimSpace(parts[i])
			}
			entry.Time = fakeClockRe.FindString(entry.DateText)
			entry.Dates = fakeDateRe.FindAllString(entry.DateText, -1)
			if len(entry.Dates) == 2 && strings.Contains(entry.DateText, " to ") {
				entry.From, entry.Until, entry.Dates = entry.Dates[0], entry.Dates[1], nil
			}
		} else {
			entry.Description, entry.DateText, entry.Dates = "Fake description of "+title+".", title, []string{on(i)}
		}
		out.Entries = append(out.Entries, entry)
	}
	data, err := json.Marshal(out)
	return string(data), usage{}, err
}

var (
	fakeDateRe  = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	fakeClockRe = regexp.MustCompile(`\b\d{2}:\d{2}\b`)
)

// writeUpArticleRe matches an Article heading in write_up's {{articles}}:
// "[A1] Source…" followed by its "Title: " line.
var writeUpArticleRe = regexp.MustCompile(`(?m)^\[(A\d+)\][^\n]*\nTitle: ([^\n]*)`)

// fakeWriteUp writes a Write-up that cites every Article: two summary
// paragraphs and three highlights, enough to pass writeups.Validate.
func fakeWriteUp(articles string) (string, usage, error) {
	matches := writeUpArticleRe.FindAllStringSubmatch(articles, -1)
	if len(matches) == 0 {
		return "", usage{}, fmt.Errorf("fake write_up: no articles")
	}
	type claim struct {
		Text  string   `json:"text"`
		Cites []string `json:"cites"`
	}
	type highlight struct {
		Title string   `json:"title"`
		Text  string   `json:"text"`
		Cites []string `json:"cites"`
	}
	var refs []string
	for _, m := range matches {
		refs = append(refs, m[1])
	}
	first := matches[0]
	summary := [][]claim{
		{{Text: strings.TrimSpace(first[2]) + ".", Cites: []string{first[1]}}},
		{{Text: fmt.Sprintf("%d reports cover this event.", len(matches)), Cites: refs}},
	}
	var highlights []highlight
	for i := 0; len(highlights) < 3; i++ {
		m := matches[i%len(matches)]
		highlights = append(highlights, highlight{Title: fmt.Sprintf("Point %d", len(highlights)+1), Text: strings.TrimSpace(m[2]) + ".", Cites: []string{m[1]}})
	}
	data, err := json.Marshal(map[string]any{"summary": summary, "highlights": highlights, "quote": nil, "perspectives": []any{}, "timeline": []any{}, "images": []string{}})
	return string(data), usage{}, err
}
