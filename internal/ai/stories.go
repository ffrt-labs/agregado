package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/felipeafreitas/agregado/internal/telemetry"
)

// Embedding is one text's vector and the model that made it
// ("provider:model"). Vectors are comparable only within one model.
type Embedding struct {
	Model  string
	Vector []float32
}

// Embed embeds text on the embedding route (AI_EMBEDDING_MODEL), for finding
// Articles that report the same event (ADR-0014).
func (p *CloudflareProvider) Embed(ctx context.Context, text string) (Embedding, error) {
	callCtx, cancel := context.WithTimeout(ctx, p.requestTimeout)
	defer cancel()
	_, span := p.tracer.Start(ctx, OpEmbedding, trace.WithAttributes(
		attribute.String(telemetry.AttrObsType, "embedding"),
		telemetry.ObservationMetadata("operation").String(OpEmbedding),
		attribute.String(telemetry.AttrObsInput, text),
	))
	defer span.End()
	result, err := p.router.Embed(callCtx, []string{text})
	span.SetAttributes(attribute.String(telemetry.AttrGenAIModel, result.Model))
	recordGeneration(span, "", result.Usage, err)
	if err != nil {
		return Embedding{Model: result.Model}, err
	}
	served, _ := parseTarget(result.Model)
	logUsage(OpEmbedding, served, result.Usage)
	return Embedding{Model: result.Model, Vector: result.Vectors[0]}, nil
}

// EventReport is what the Story judge reads of one Article: its title, its
// stored Summary and when it was published.
type EventReport struct {
	Title, Summary, Published string
}

// StoryMatch asks whether article reports the event story's Articles share
// (ADR-0014): the cheap confirming call after article was found near one of
// them. It reads the Story as a whole, so an Article that resembles only one
// member, or a roundup of several events, is "no".
func (p *CloudflareProvider) StoryMatch(ctx context.Context, article EventReport, story []EventReport) (bool, error) {
	parts := make([]string, len(story))
	for i, r := range story {
		parts[i] = fmt.Sprintf("%d. %s (published %s)\n%s", i+1, r.Title, r.Published, flattenSummary(r.Summary))
	}
	result, err := p.completeTemplate(ctx, OpStoryMatch, map[string]string{
		"story_articles": strings.Join(parts, "\n\n"),
		"article_title":  article.Title, "article_summary": flattenSummary(article.Summary), "article_published": article.Published,
	}, storyMatchOptions)
	if err != nil {
		return false, err
	}
	return parseStoryMatch(result)
}

// parseStoryMatch reads {"story_event":"…","article_event":"…","belongs":bool}.
// The model names both events first because that makes it compare them; the
// names are kept only in the trace.
func parseStoryMatch(result string) (bool, error) {
	var answer struct {
		Belongs *bool `json:"belongs"`
	}
	if err := json.Unmarshal([]byte(extractJSON(result)), &answer); err != nil {
		return false, fmt.Errorf("%s: answer %q: %w", OpStoryMatch, result, err)
	}
	if answer.Belongs == nil {
		return false, fmt.Errorf("%s: answer %q has no belongs", OpStoryMatch, result)
	}
	return *answer.Belongs, nil
}

// yesNo reads a judge's one-word answer (continuation), loose
// about case, spaces and a trailing full stop. Anything else is an error.
func yesNo(op, answer string) (bool, error) {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(answer), ".!\"'")) {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	}
	return false, fmt.Errorf("%s: answer %q is neither yes nor no", op, answer)
}
