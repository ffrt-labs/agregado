package writeups

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// heatingLaw is one Story: two Outlets' Articles and the material the model
// was given for them.
func heatingLaw() (Story, Input) {
	story := Story{ID: "story-1", Members: []stories.Member{
		{ArticleID: "dw-1", SourceID: "1", SourceTitle: "DW", SourceType: sources.Outlet, Title: "Bundestag beschließt Heizungsgesetz", CanonicalURL: "https://dw.com/1"},
		{ArticleID: "nyt-1", SourceID: "2", SourceTitle: "NYT", SourceType: sources.Outlet, Title: "German parliament passes heating law", CanonicalURL: "https://nyt.com/1"},
	}}
	input := Input{
		Articles: []InputArticle{
			{Ref: "A1", ArticleID: "dw-1", Source: "DW", Title: "Bundestag beschließt Heizungsgesetz", Content: `Der Bundestag hat das Gesetz beschlossen. "Das ist ein guter Tag", sagte Habeck.`},
			{Ref: "A2", ArticleID: "nyt-1", Source: "NYT", Title: "German parliament passes heating law", Content: `Lawmakers passed the bill 395 to 270. "This is a bad law," said Merz.`},
		},
		Images: []InputImage{{Ref: "I1", ArticleRef: "A2", URL: "https://nyt.com/img.jpg", Alt: "The Bundestag"}},
	}
	return story, input
}

// threeHighlights are the fewest a Write-up keeps.
func threeHighlights() []DraftHighlight {
	return []DraftHighlight{
		{Title: "The vote", Text: "395 to 270.", Cites: []string{"A2"}},
		{Title: "The minister", Text: "Habeck welcomed it.", Cites: []string{"A1"}},
		{Title: "The opposition", Text: "Merz called it a bad law.", Cites: []string{"A2"}},
	}
}

func TestValidateKeepsOnlyClaimsCitingAnArticleOfTheStory(t *testing.T) {
	story, input := heatingLaw()
	draft := Draft{Summary: [][]DraftClaim{
		{{Text: "The Bundestag passed the heating law.", Cites: []string{"A1", "A2"}},
			{Text: "An invented claim.", Cites: []string{"A9"}},
			{Text: "An uncited claim."}},
		{{Text: "The vote was 395 to 270.", Cites: []string{"A2", "A7"}}},
	}, Highlights: threeHighlights()}
	w, err := Validate(story, input, draft)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]Claim{
		{{Text: "The Bundestag passed the heating law.", Cites: []string{"dw-1", "nyt-1"}}},
		{{Text: "The vote was 395 to 270.", Cites: []string{"nyt-1"}}},
	}
	if !reflect.DeepEqual(w.Summary, want) {
		t.Fatalf("summary = %+v, want %+v", w.Summary, want)
	}
	assertCitationsResolve(t, story, w)
}

func TestValidateFailsWithoutACitedSummary(t *testing.T) {
	story, input := heatingLaw()
	_, err := Validate(story, input, Draft{Summary: [][]DraftClaim{{{Text: "Nothing cited."}}}, Highlights: threeHighlights()})
	if err == nil {
		t.Fatal("want an error: a Write-up always has a cited summary")
	}
}

func TestValidateDropsEmptyAndUnsupportedSections(t *testing.T) {
	story, input := heatingLaw()
	draft := Draft{
		Summary:    [][]DraftClaim{{{Text: "Passed.", Cites: []string{"A1"}}}},
		Highlights: append(threeHighlights(), DraftHighlight{Title: "", Text: "No title", Cites: []string{"A1"}}, DraftHighlight{Title: "Vote", Text: "395 to 270.", Cites: []string{"A9"}}),
		// A paraphrase is not a quote.
		Quote: &DraftQuote{Text: "This is a terrible law", Speaker: "Merz", Article: "A2"},
		// One Source alone is no disagreement.
		Perspectives: []DraftCited{{Text: "Critics call it costly.", Cites: []string{"A2"}}},
		// One dated development is no timeline.
		Timeline: []DraftEvent{{Date: "2026-12-08", Text: "The vote.", Cites: []string{"A2"}}},
		Images:   []string{"I7"},
	}
	w, err := Validate(story, input, draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Highlights) != 3 || w.Quote != nil || w.Perspectives != nil || w.Timeline != nil || w.Images != nil {
		t.Fatalf("want the untitled and uncited highlights and every optional section dropped, got %+v", w)
	}
}

// #256: a Write-up always has 3 to 5 titled highlights.
func TestValidateFailsWithFewerThanThreeHighlights(t *testing.T) {
	story, input := heatingLaw()
	draft := Draft{
		Summary:    [][]DraftClaim{{{Text: "Passed.", Cites: []string{"A1"}}}},
		Highlights: append(threeHighlights()[:2], DraftHighlight{Title: "Invented", Text: "x", Cites: []string{"A9"}}),
	}
	if _, err := Validate(story, input, draft); !errors.Is(err, ErrTooFewHighlights) {
		t.Fatalf("err = %v, want ErrTooFewHighlights", err)
	}
}

// ADR-0006 allows a short attributed quote, not a passage of the Article.
func TestValidateDropsAQuoteLongerThanAShortOne(t *testing.T) {
	story, input := heatingLaw()
	long := strings.Repeat("word ", MaxQuoteWords) + "end"
	input.Articles[1].Content += ` "` + long + `," said Merz.`
	draft := Draft{
		Summary:    [][]DraftClaim{{{Text: "Passed.", Cites: []string{"A1"}}}},
		Highlights: threeHighlights(),
		Quote:      &DraftQuote{Text: long, Speaker: "Merz", Article: "A2"},
	}
	w, err := Validate(story, input, draft)
	if err != nil {
		t.Fatal(err)
	}
	if w.Quote != nil {
		t.Fatalf("quote = %+v, want a long quote dropped", w.Quote)
	}
}

func TestValidateKeepsSupportedSections(t *testing.T) {
	story, input := heatingLaw()
	draft := Draft{
		Summary: [][]DraftClaim{{{Text: "Passed.", Cites: []string{"A1"}}}},
		Highlights: []DraftHighlight{
			{Title: "The vote", Text: "395 to 270.", Cites: []string{"A2"}},
			{Title: "The minister", Text: "Habeck welcomed it.", Cites: []string{"A1"}},
			{Title: "Three", Text: "x", Cites: []string{"A1"}}, {Title: "Four", Text: "x", Cites: []string{"A1"}},
			{Title: "Five", Text: "x", Cites: []string{"A1"}}, {Title: "Six", Text: "x", Cites: []string{"A1"}},
		},
		Quote: &DraftQuote{Text: "This is a bad law,", Speaker: "Friedrich Merz", Article: "A2"},
		Perspectives: []DraftCited{
			{Text: "DW frames it as a climate win.", Cites: []string{"A1"}},
			{Text: "The NYT stresses the opposition.", Cites: []string{"A2"}},
		},
		Timeline: []DraftEvent{
			{Date: "2026-11-01", Text: "The bill is tabled.", Cites: []string{"A1"}},
			{Date: "2026-12-08", Text: "The Bundestag passes it.", Cites: []string{"A2"}},
		},
		Images: []string{"I1"},
	}
	w, err := Validate(story, input, draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Highlights) != MaxHighlights {
		t.Fatalf("highlights = %d, want capped at %d", len(w.Highlights), MaxHighlights)
	}
	if w.Quote == nil || w.Quote.ArticleID != "nyt-1" || w.Quote.Speaker != "Friedrich Merz" || w.Quote.Source != "NYT" {
		t.Fatalf("quote = %+v, want Merz's, attributed to the NYT Article", w.Quote)
	}
	if len(w.Perspectives) != 2 || len(w.Timeline) != 2 {
		t.Fatalf("perspectives/timeline = %d/%d, want 2/2", len(w.Perspectives), len(w.Timeline))
	}
	wantImage := []Image{{URL: "https://nyt.com/img.jpg", Alt: "The Bundestag", ArticleID: "nyt-1", Credit: "NYT"}}
	if !reflect.DeepEqual(w.Images, wantImage) {
		t.Fatalf("images = %+v, want %+v", w.Images, wantImage)
	}
	wantSources := []Source{
		{ArticleID: "dw-1", SourceTitle: "DW", Title: "Bundestag beschließt Heizungsgesetz", CanonicalURL: "https://dw.com/1"},
		{ArticleID: "nyt-1", SourceTitle: "NYT", Title: "German parliament passes heating law", CanonicalURL: "https://nyt.com/1"},
	}
	if !reflect.DeepEqual(w.Sources, wantSources) {
		t.Fatalf("sources = %+v, want the Story's members frozen", w.Sources)
	}
	assertCitationsResolve(t, story, w)
}

func TestLedeIsTheFirstSentenceOfTheSummary(t *testing.T) {
	w := WriteUp{Summary: [][]Claim{{{Text: "  The Bundestag passed the law. It did so late."}, {Text: "Second."}}}}
	if got := w.Lede(); got != "The Bundestag passed the law." {
		t.Fatalf("lede = %q", got)
	}
	if (WriteUp{}).Lede() != "" {
		t.Fatal("an empty Write-up has no lede")
	}
}

// assertCitationsResolve is acceptance 1: every citation is an Article in
// the Story.
func assertCitationsResolve(t *testing.T, story Story, w WriteUp) {
	t.Helper()
	in := map[string]bool{}
	for _, m := range story.Members {
		in[m.ArticleID] = true
	}
	for _, id := range w.Citations() {
		if !in[id] {
			t.Fatalf("citation %q is not an Article of the Story", id)
		}
	}
	if strings.Contains(strings.Join(w.Citations(), ","), "A") {
		t.Fatal("citations must be Article ids, not the model's refs")
	}
}

// The model sometimes repeats its refs in the text as well as in cites; the
// reader sees the citations, so the inline markers are noise.
func TestValidateStripsRefsWrittenIntoTheText(t *testing.T) {
	story, input := heatingLaw()
	highlights := threeHighlights()
	highlights[0].Text = "395 to 270 [A2]."
	draft := Draft{
		Summary: [][]DraftClaim{{
			{Text: "The Bundestag passed the heating law [A1, A2].", Cites: []string{"A1", "A2"}},
			{Text: "The vote was 395 to 270 (A2), after a long debate [A1][A2]", Cites: []string{"A2"}},
			{Text: "[A1]", Cites: []string{"A1"}},
		}},
		Highlights: highlights,
		Timeline: []DraftEvent{
			{Date: "2026-06-01", Text: "The bill was drafted [A1].", Cites: []string{"A1"}},
			{Date: "2026-12-17", Text: "Parliament passed it [A2; A1].", Cites: []string{"A2"}},
		},
	}
	w, err := Validate(story, input, draft)
	if err != nil {
		t.Fatal(err)
	}
	want := []Claim{
		{Text: "The Bundestag passed the heating law.", Cites: []string{"dw-1", "nyt-1"}},
		{Text: "The vote was 395 to 270, after a long debate", Cites: []string{"nyt-1"}},
	}
	if !reflect.DeepEqual(w.Summary, [][]Claim{want}) {
		t.Fatalf("summary = %+v, want %+v", w.Summary, [][]Claim{want})
	}
	if got := w.Highlights[0].Text; got != "395 to 270." {
		t.Errorf("highlight = %q, want %q", got, "395 to 270.")
	}
	if got := []string{w.Timeline[0].Text, w.Timeline[1].Text}; !reflect.DeepEqual(got, []string{"The bill was drafted.", "Parliament passed it."}) {
		t.Errorf("timeline = %q", got)
	}
}
