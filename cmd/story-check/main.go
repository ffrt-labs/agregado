// Command story-check is the live check of Story matching (#253, ADR-0014).
// It asks the configured story_match route whether each Article of
// testdata/cases.json belongs to its Story, and embeds two fixed pairs with
// the configured embedding route to check that one event's reports are near
// enough to be judged. No database, no Langfuse: the in-code prompt is used.
//
//	make story-check            # reads .env: AI_* routes and provider keys
//
// The cases are real Articles from production: Stories that once mixed two
// events, and Stories that must stay whole. Run it before promoting a new
// story_match prompt or model. Exits non-zero if any case comes out wrong.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"time"

	"github.com/caarlos0/env/v10"
	"github.com/joho/godotenv"

	"github.com/felipeafreitas/agregado/internal/ai"
	"github.com/felipeafreitas/agregado/internal/config"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// matchCase is an Article and the Story it was, or was not, part of.
type matchCase struct {
	Name    string           `json:"name"`
	Article ai.EventReport   `json:"article"`
	Story   []ai.EventReport `json:"story"`
	Belongs bool             `json:"belongs"`
}

//go:embed testdata/cases.json
var matchCasesJSON []byte

type pairCase struct {
	Name      string
	A, B      ai.EventReport
	SameEvent bool
}

// cases are written as the Summary lead extract stores them (title, then the
// opening of the report). Replace them with real Articles from your Sources
// when you have a German Outlet subscribed: see README "Stories and
// pgvector".
var cases = []pairCase{
	{
		Name:      "one event, German and English",
		SameEvent: true,
		A: ai.EventReport{Published: "2026-07-05",
			Title:   "Bundestag beschließt umstrittenes Heizungsgesetz",
			Summary: "Bundestag beschließt umstrittenes Heizungsgesetz\nNach monatelangem Streit in der Ampel-Koalition hat der Bundestag am Freitag das Gebäudeenergiegesetz verabschiedet. Neue Heizungen müssen künftig zu 65 Prozent mit erneuerbaren Energien betrieben werden. Die Opposition kündigte an, gegen das Verfahren zu klagen."},
		B: ai.EventReport{Published: "2026-07-05",
			Title:   "German parliament passes contested heating law",
			Summary: "German parliament passes contested heating law\nGermany's Bundestag on Friday approved the building energy law after months of infighting in the governing coalition. New heating systems will have to run on 65 percent renewable energy. The opposition said it would challenge the process in court."},
	},
	{
		Name:      "two announcements by one company",
		SameEvent: false,
		A: ai.EventReport{Published: "2026-10-02",
			Title:   "OpenAI launches its own web browser",
			Summary: "OpenAI launches its own web browser\nOpenAI released a web browser built around ChatGPT on Thursday, available first on macOS. The browser can act on pages for the user and remembers browsing context."},
		B: ai.EventReport{Published: "2026-10-03",
			Title:   "OpenAI raises $40bn at a $300bn valuation",
			Summary: "OpenAI raises $40bn at a $300bn valuation\nOpenAI closed a funding round of $40 billion led by SoftBank, valuing the company at $300 billion. The money goes to compute and research."},
	},
}

func main() {
	godotenv.Load()
	var cfg config.AI
	var storyCfg config.Stories
	if err := env.Parse(&cfg); err != nil {
		fail(err)
	}
	if err := env.Parse(&storyCfg); err != nil {
		fail(err)
	}
	router, err := ai.NewRouter(ai.RouterConfig{
		Chat: cfg.Model, Embedding: cfg.EmbeddingModel, Operations: cfg.OperationModels,
		CloudflareAccountID: cfg.CloudflareAccountID, CloudflareAPIToken: cfg.CloudflareAPIToken,
		OpenRouterAPIKey: cfg.OpenRouterAPIKey, AnthropicAPIKey: cfg.AnthropicAPIKey,
		OpenAIBaseURL: cfg.OpenAIBaseURL, OpenAIAPIKey: cfg.OpenAIAPIKey, Timeout: cfg.RequestTimeout,
	})
	if err != nil {
		fail(err)
	}
	provider := ai.NewCloudflareProvider(cfg.CloudflareAccountID, cfg.CloudflareAPIToken, cfg.Model, cfg.RequestTimeout, cfg.MaxContentChars, nil, ai.WithRouter(router))
	maxDistance := storyCfg.MaxDistance
	if maxDistance <= 0 {
		maxDistance = stories.DefaultMaxDistance
	}
	fmt.Printf("embedding %s, story_match %s, max distance %.2f\n\n", cfg.EmbeddingModel, router.Route(ai.OpStoryMatch).Primary, maxDistance)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	failed := 0
	for _, c := range cases {
		distance, same, err := check(ctx, provider, c)
		if err != nil {
			fmt.Printf("ERROR %s: %v\n", c.Name, err)
			failed++
			continue
		}
		status := "PASS"
		if !passes(c, distance, same, maxDistance) {
			status = "FAIL"
			failed++
		}
		fmt.Printf("%s %s: distance %.3f, judge says same event: %v (want %v)\n", status, c.Name, distance, same, c.SameEvent)
	}
	var matches []matchCase
	if err := json.Unmarshal(matchCasesJSON, &matches); err != nil {
		fail(err)
	}
	for _, c := range matches {
		got, err := stories.Matches(ctx, judge{provider}, stories.Report(c.Article), reports(c.Story))
		status := "PASS"
		if err != nil || got != c.Belongs {
			status = "FAIL"
			failed++
		}
		fmt.Printf("%s %s: belongs %v (want %v) %v\n", status, c.Name, got, c.Belongs, errText(err))
	}
	fmt.Printf("\n%d of %d wrong\n", failed, len(cases)+len(matches))
	if failed > 0 {
		os.Exit(1)
	}
}

// judge adapts the routed model layer to stories.Judge, as cmd/agregado does.
type judge struct{ provider *ai.CloudflareProvider }

func (j judge) Belongs(ctx context.Context, article stories.Report, story []stories.Report) (bool, error) {
	in := make([]ai.EventReport, len(story))
	for i, r := range story {
		in[i] = ai.EventReport(r)
	}
	return j.provider.StoryMatch(ctx, ai.EventReport(article), in)
}

func reports(in []ai.EventReport) []stories.Report {
	out := make([]stories.Report, len(in))
	for i, r := range in {
		out[i] = stories.Report(r)
	}
	return out
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func check(ctx context.Context, p *ai.CloudflareProvider, c pairCase) (float64, bool, error) {
	a, err := p.Embed(ctx, stories.EmbeddingText(c.A.Title, c.A.Summary))
	if err != nil {
		return 0, false, err
	}
	b, err := p.Embed(ctx, stories.EmbeddingText(c.B.Title, c.B.Summary))
	if err != nil {
		return 0, false, err
	}
	if a.Model != b.Model {
		return 0, false, fmt.Errorf("embedded by %s and %s (a fallback served one): not comparable", a.Model, b.Model)
	}
	distance, err := cosineDistance(a.Vector, b.Vector)
	if err != nil {
		return 0, false, err
	}
	same, err := stories.Matches(ctx, judge{p}, stories.Report(c.B), reports([]ai.EventReport{c.A}))
	return distance, same, err
}

// passes reports whether matching treats the pair as it should: a same-event
// pair must be near enough to be judged and be confirmed; a different-event
// pair must be kept apart by distance or by the judge.
func passes(c pairCase, distance float64, judgedSame bool, maxDistance float64) bool {
	matched := distance <= maxDistance && judgedSame
	return matched == c.SameEvent
}

// cosineDistance is pgvector's <=>: 1 - cosine similarity.
func cosineDistance(a, b []float32) (float64, error) {
	if len(a) != len(b) {
		return 0, fmt.Errorf("vectors of %d and %d dimensions", len(a), len(b))
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0, fmt.Errorf("zero vector")
	}
	return 1 - dot/(math.Sqrt(na)*math.Sqrt(nb)), nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "story-check:", err)
	os.Exit(2)
}
