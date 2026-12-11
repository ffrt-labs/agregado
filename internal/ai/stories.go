package ai

import (
	"context"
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

// EventReport is what the same-event judge reads of one Article: its title,
// its stored Summary and when it was published.
type EventReport struct {
	Title, Summary, Published string
}

// SameEvent asks whether a and b report the same event (ADR-0014): the
// cheap confirming call after two Articles were found near each other. Same
// topic but a different event is "no".
func (p *CloudflareProvider) SameEvent(ctx context.Context, a, b EventReport) (bool, error) {
	result, err := p.completeTemplate(ctx, OpSameEvent, map[string]string{
		"a_title": a.Title, "a_summary": flattenSummary(a.Summary), "a_published": a.Published,
		"b_title": b.Title, "b_summary": flattenSummary(b.Summary), "b_published": b.Published,
	}, shortAnswerOptions)
	if err != nil {
		return false, err
	}
	return yesNo(OpSameEvent, result)
}

// yesNo reads a judge's one-word answer (same_event, continuation), loose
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
