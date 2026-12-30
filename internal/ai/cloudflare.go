package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/domain"
	"github.com/felipeafreitas/agregado/internal/telemetry"
	"github.com/felipeafreitas/agregado/internal/textutil"
)

// defaultMaxContentChars bounds how much article body we feed the model when
// the caller doesn't configure a budget.
const defaultMaxContentChars = 8000

// defaultCategorySlugs is the fallback allowed_slugs variable of the categorize
// prompt when no live tags are available (nil TagLister or empty result), so the
// prompt is always well-formed.
var defaultCategorySlugs = []string{"tech", "business", "personal", "politics", "economy", "science", "health", "entertainment"}

// jsonFenceRe matches a Markdown code fence (with or without a "json"
// language tag), capturing its content.
var jsonFenceRe = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)\\s*```")

// extractJSON recovers the JSON body from a model response that wraps its
// answer in a Markdown code fence — observed live from the configured
// reasoning model (agregado#145's digest-select call failed to decode with
// "invalid character '`' looking for beginning of value" because its answer
// arrived as ```json\n{...}\n``` rather than raw JSON). Responses that are
// already plain JSON pass through unchanged (just trimmed), so this is safe
// to apply unconditionally rather than only on a fenced response.
func extractJSON(s string) string {
	if m := jsonFenceRe.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	return strings.TrimSpace(s)
}

// defaultRequestTimeout bounds a single Cloudflare call when the caller
// doesn't configure one. Digest compute makes several of these calls
// sequentially (categorize per article, summarize per group, then the
// overview) sharing one overall budget — without a per-call cap, one slow
// request can exhaust that budget and starve every call queued behind it.
// Kept in sync with config.AI.RequestTimeout's default (internal/config):
// agregado#145's live verification timed out the frontier-select call at the
// old 30s under normal latency for the configured reasoning model, which
// emits a verbose reasoning trace before its actual answer.
const defaultRequestTimeout = 90 * time.Second

type CloudflareProvider struct {
	baseURL         string
	accountID       string
	apiToken        string
	model           string
	client          *http.Client
	requestTimeout  time.Duration
	maxContentChars int

	// router sends each operation to its provider and model (#253); nil
	// until NewCloudflareProvider builds the Workers-AI-only default.
	router *Router

	templates TemplateStore // Langfuse-managed prompts; nil → in-code defaults
	tags      TagLister     // live category slugs for categorize; nil → defaultCategorySlugs
	tracer    trace.Tracer
}

type Messages struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func NewCloudflareProvider(accountID, apiToken, model string, requestTimeout time.Duration, maxContentChars int, tags TagLister, opts ...CloudflareOption) *CloudflareProvider {
	if requestTimeout <= 0 {
		requestTimeout = defaultRequestTimeout
	}
	if maxContentChars <= 0 {
		maxContentChars = defaultMaxContentChars
	}
	p := &CloudflareProvider{
		baseURL:         DefaultBaseURL,
		accountID:       accountID,
		apiToken:        apiToken,
		model:           model,
		client:          &http.Client{Timeout: requestTimeout},
		requestTimeout:  requestTimeout,
		maxContentChars: maxContentChars,
		tags:            tags,
		tracer:          noop.NewTracerProvider().Tracer(telemetry.TracerName),
	}
	for _, opt := range opts {
		opt(p)
	}
	if p.router == nil {
		// Without WithRouter every operation runs on model at Workers AI, as
		// before the model layer was provider-agnostic.
		p.router = &Router{
			backends: map[string]backend{ProviderCloudflare: &workersAI{baseURL: p.baseURL, accountID: accountID, token: apiToken, client: p.client}},
			chat:     Route{Primary: Target{ProviderCloudflare, model}},
		}
	}
	return p
}

// WithRouter routes each operation by configuration (provider, model and
// fallback per operation) instead of the single Workers AI model.
func WithRouter(r *Router) CloudflareOption {
	return func(p *CloudflareProvider) {
		if r != nil {
			p.router = r
		}
	}
}

// categorySlugs returns the live tag slugs, or the built-in fallback list.
func (p *CloudflareProvider) categorySlugs(ctx context.Context) []string {
	if p.tags != nil {
		if slugs, err := p.tags.CategorySlugs(ctx); err == nil && len(slugs) > 0 {
			return slugs
		}
	}
	return defaultCategorySlugs
}

// complete runs an AI call and records the request/response to the log sink,
// whether it succeeds or fails. The operation label ties the log row to the
// caller (score/categorize/summarize/digest).
//
// Each call gets its own bounded context (p.requestTimeout) rather than
// inheriting whatever's left on the caller's deadline: digest compute makes
// several of these calls back to back under one overall budget, and a single
// slow call must not eat the time reserved for the calls after it.
func (p *CloudflareProvider) complete(ctx context.Context, operation, systemPrompt, userPrompt string) (string, error) {
	return p.completeWith(ctx, operation, systemPrompt, userPrompt, callOptions{})
}

// callOptions are per-call generation controls. The zero value sends neither
// field, leaving Workers AI's model defaults in place.
type callOptions struct {
	// MaxCompletionTokens caps generated tokens; 0 leaves it unset.
	MaxCompletionTokens int
	// DisableThinking asks the chat template to skip the reasoning trace.
	DisableThinking bool
}

// selectOptions keep the digest-select call well inside p.requestTimeout.
// With reasoning on, the 2026-10-22 call spent 71s emitting 3,876 completion
// tokens for an answer of a few hundred, and 2026-10-23's ran past 90s. The
// answer is at most 10 IDs, so 1024 tokens is ample once thinking is off; if
// the model ever reasons anyway, the call stops at the cap and fails fast as
// truncated instead of running into the timeout.
var selectOptions = callOptions{MaxCompletionTokens: 1024, DisableThinking: true}

// Ingestion calls answer with a slug, a digit, or a short JSON Summary, yet
// with reasoning on they averaged ~620 (categorize), ~1,370 (preference_score)
// and ~1,060 (article_summary) completion tokens on 2026-10-23 — most of
// Agregado's ~12k neurons/24h against Workers AI's 10k free allocation.
// The caps leave room for the answer only: 32 for a slug or digit, 512 for a
// Summary (the longest stored one is 688 chars, about 200 tokens).
var (
	shortAnswerOptions    = callOptions{MaxCompletionTokens: 32, DisableThinking: true}
	storyMatchOptions     = callOptions{MaxCompletionTokens: 160, DisableThinking: true}
	articleSummaryOptions = callOptions{MaxCompletionTokens: 512, DisableThinking: true}
)

func (p *CloudflareProvider) completeWith(ctx context.Context, operation, systemPrompt, userPrompt string, opts callOptions) (string, error) {
	return p.call(ctx, operation, systemPrompt, userPrompt, opts, nil)
}

// call makes one model call. from is the prompt and variables the messages
// were compiled from, or nil for an operation that builds them in Go.
func (p *CloudflareProvider) call(ctx context.Context, operation, systemPrompt, userPrompt string, opts callOptions, from *compiledPrompt) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, p.requestTimeout)
	defer cancel()

	// The generation span hangs off ctx's span (the enrichment or Digest
	// trace) and ends before this returns, so it never outlives the call.
	route := p.router.Route(operation)
	_, span := p.tracer.Start(ctx, operation, trace.WithAttributes(generationAttrs(operation, route.Primary.Model, systemPrompt, userPrompt, opts, from)...))
	defer span.End()

	req := ChatRequest{System: systemPrompt, User: userPrompt, MaxTokens: opts.MaxCompletionTokens, DisableThinking: opts.DisableThinking}
	c := Call{Operation: operation}
	if from != nil {
		c.Vars = from.vars
	}
	result, err := p.router.Chat(callCtx, c, req)
	if result.Served != route.Primary {
		span.SetAttributes(attribute.String(telemetry.AttrGenAIModel, result.Served.Model))
	}
	used := result.Usage
	recordGeneration(span, result.Content, used, err)
	logUsage(operation, result.Served, used)
	return result.Content, err
}

// logUsage logs one call's tokens, with a neuron estimate for Workers AI.
func logUsage(operation string, served Target, used usage) {
	if used.Prompt+used.Completion == 0 {
		return
	}
	attrs := []any{"component", "ai", "operation", operation, "model", served.Model, "provider", served.Provider,
		"prompt_tokens", used.Prompt, "completion_tokens", used.Completion}
	if served.Provider == ProviderCloudflare {
		if n, ok := used.neurons(served.Model); ok {
			attrs = append(attrs, "neurons", math.Round(n*100)/100)
		}
	}
	slog.Info("ai: usage", attrs...)
}

// completionRequest builds the Workers AI request body. enable_thinking goes
// through chat_template_kwargs, the model's pass-through to its chat template.
func completionRequest(systemPrompt, userPrompt string, opts callOptions) ([]byte, error) {
	body := struct {
		Messages            []Messages     `json:"messages"`
		MaxCompletionTokens int            `json:"max_completion_tokens,omitempty"`
		ChatTemplateKwargs  map[string]any `json:"chat_template_kwargs,omitempty"`
	}{
		Messages: []Messages{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		MaxCompletionTokens: opts.MaxCompletionTokens,
	}
	if opts.DisableThinking {
		body.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
	}
	return json.Marshal(body)
}

// decodeCompletion reads a Workers AI response. A completion cut off by the
// token cap is an error rather than content: its text is a partial answer
// (or reasoning) that would only fail later as malformed JSON.
func decodeCompletion(r io.Reader) (string, usage, error) {
	var result struct {
		Result struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage struct {
				Prompt     int `json:"prompt_tokens"`
				Completion int `json:"completion_tokens"`
			} `json:"usage"`
		} `json:"result"`
		Success bool `json:"success"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}

	if err := json.NewDecoder(r).Decode(&result); err != nil {
		return "", usage{}, fmt.Errorf("decoding result: %w", err)
	}

	if !result.Success {
		return "", usage{}, callFailed(fmt.Errorf("cloudflare AI error: %v", result.Errors), http.StatusOK)
	}

	used := usage{Prompt: result.Result.Usage.Prompt, Completion: result.Result.Usage.Completion}
	if len(result.Result.Choices) == 0 {
		return "", used, fmt.Errorf("cloudflare AI returned no choices")
	}
	choice := result.Result.Choices[0]
	if choice.FinishReason == "length" {
		return "", used, fmt.Errorf("cloudflare AI response truncated at the token cap (%d completion tokens)", used.Completion)
	}

	return choice.Message.Content, used, nil
}

// defaultSummarizeExcerptChars bounds each article's content excerpt in the
// Summarize prompt. Titles alone (the old behavior) give the model nothing
// to summarize but its own prior guesses at relevance; a real excerpt plus
// the article's already-computed RelevanceReason gives it substance without
// re-paying for a full body per article.
const defaultSummarizeExcerptChars = 400

func (p *CloudflareProvider) Summarize(ctx context.Context, articles []domain.Article) (string, error) {
	systemPrompt := DefaultPrompts[OpSummarize]

	excerptBudget := defaultSummarizeExcerptChars
	if n := len(articles); n > 0 {
		if perArticle := p.maxContentChars / n; perArticle < excerptBudget {
			excerptBudget = perArticle
		}
	}

	var body strings.Builder
	for _, a := range articles {
		fmt.Fprintf(&body, "- %s\n", a.Title)
		if a.RelevanceReason != nil && *a.RelevanceReason != "" {
			fmt.Fprintf(&body, "  Why it matters: %s\n", *a.RelevanceReason)
		}
		if excerpt := textutil.Clean(a.BestText(), excerptBudget); excerpt != "" {
			fmt.Fprintf(&body, "  Excerpt: %s\n", excerpt)
		}
	}
	userPrompt := fmt.Sprintf("Articles:\n%s\nSummary:", body.String())

	return p.complete(ctx, OpSummarize, systemPrompt, userPrompt)
}

// SummarizeArticle produces the machine-input Summary for one Article (ADR 0009):
// the raw model response to the structured-claims prompt. Validation and the
// lead-extract fallback live in internal/articleindex, which owns the contract.
func (p *CloudflareProvider) SummarizeArticle(ctx context.Context, title, content string) (string, error) {
	return p.completeTemplate(ctx, OpArticleSummary, map[string]string{
		"title":   title,
		"content": textutil.Clean(content, p.maxContentChars),
	}, articleSummaryOptions)
}

func (p *CloudflareProvider) Digest(ctx context.Context, topicSummaries []string) (string, error) {
	systemPrompt := DefaultPrompts[OpDigest]
	userPrompt := "Topic summaries:\n" + strings.Join(topicSummaries, "\n") + "\n\nIntroduction:"

	return p.complete(ctx, OpDigest, systemPrompt, userPrompt)
}

// Select performs the Digest's single frontier-model call. Selection and its
// explanations travel together so a retry can persist one coherent artifact.
func (p *CloudflareProvider) Select(ctx context.Context, candidates []digestartifact.Candidate) ([]digestartifact.Choice, error) {
	type candidate struct {
		ID, Title, Summary string
		Score              int
		Topics             []string
		Exploration        bool
	}
	payload := make([]candidate, len(candidates))
	for i, c := range candidates {
		payload[i] = candidate{c.ID, c.Title, selectionSummary(c.Article), c.Score, c.Topics, c.Exploration}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	result, err := p.completeTemplate(ctx, OpDigestSelect, map[string]string{"candidates": string(data)}, selectOptions)
	if err != nil {
		return nil, err
	}
	ids, err := decodeSelection(result)
	if err != nil {
		return nil, err
	}
	choices := make([]digestartifact.Choice, len(ids))
	for i, id := range ids {
		choices[i] = digestartifact.Choice{ArticleID: id}
	}
	return choices, nil
}

// selectionSummary is a candidate's Summary as the selection model reads it.
// A Story adds who covered it, so the digest_select prompt need not change.
func selectionSummary(a digestartifact.Article) string {
	summary := flattenSummary(a.Summary)
	if a.IsStory() {
		summary += fmt.Sprintf(" [Story covered by %d Sources: %s]", a.Coverage, strings.Join(a.Sources, ", "))
	}
	return summary
}

// decodeSelection reads the ordered IDs OpDigestSelect's prompt promises:
// {"article_ids":["..."]}.
func decodeSelection(result string) ([]string, error) {
	var response struct {
		ArticleIDs []string `json:"article_ids"`
	}
	if err := json.Unmarshal([]byte(extractJSON(result)), &response); err != nil {
		return nil, unusable(fmt.Errorf("decode digest selection: %w", err))
	}
	return response.ArticleIDs, nil
}

// flattenSummary turns a stored Summary into plain text for the selection
// payload, so the model does not read JSON inside a JSON string. It accepts
// the three stored forms: structured JSON, the plain-text lead extract
// (returned unchanged), and either with a leading [content: partial] line.
func flattenSummary(summary string) string {
	const partialMarker = "[content: partial]"
	body, prefix := summary, ""
	if rest, ok := strings.CutPrefix(summary, partialMarker+"\n"); ok {
		body, prefix = rest, partialMarker+" "
	}
	var s struct {
		Kind     string   `json:"kind"`
		Claims   []string `json:"claims"`
		Entities []string `json:"entities"`
	}
	if err := json.Unmarshal([]byte(body), &s); err != nil || len(s.Claims) == 0 {
		return summary
	}
	out := s.Kind + ": " + strings.Join(s.Claims, "; ")
	if len(s.Entities) > 0 {
		out += " (entities: " + strings.Join(s.Entities, ", ") + ")"
	}
	return prefix + out
}

func (p *CloudflareProvider) Categorize(ctx context.Context, title, content string) (string, error) {
	slug, _, err := p.categorize(ctx, title, content)
	return slug, err
}

func (p *CloudflareProvider) Reason(ctx context.Context, title, content string) (string, error) {
	systemPrompt := DefaultPrompts[OpReason]
	userPrompt := fmt.Sprintf("Title: %s\n\nContent: %s", title, textutil.Clean(content, p.maxContentChars))

	result, err := p.complete(ctx, OpReason, systemPrompt, userPrompt)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(result), nil
}

func (p *CloudflareProvider) Score(ctx context.Context, title, content string, topicWeights map[string]float64) (int, error) {
	systemPrompt := DefaultPrompts[OpScore]

	var weights strings.Builder
	for topic, w := range topicWeights {
		fmt.Fprintf(&weights, "- %s: %.1f\n", topic, w)
	}

	userPrompt := fmt.Sprintf("Title: %s\n\nContent: %s\n\nTopic interest weights (1.0 = neutral, higher = more interested): %s", title, textutil.Clean(content, p.maxContentChars), weights.String())

	result, err := p.complete(ctx, OpScore, systemPrompt, userPrompt)
	if err != nil {
		return 0, err
	}

	return parseScore(result)
}

// PreferenceScore is an Article's Score and whether it matches a topic the
// reader skips (Skipped, #255). A low Score means "not for me"; Skipped means
// "keep it away from me".
type PreferenceScore struct {
	Score   int  `json:"score"`
	Skipped bool `json:"skipped"`
}

// ScoreWithPreferences scores a Reader Article against the accepted
// PREFERENCES.md verbatim. It is separate from the legacy topic-weight scorer
// because preference scoring belongs to Agregado, not shared enrichment code.
func (p *CloudflareProvider) ScoreWithPreferences(ctx context.Context, title, content, preferences string) (PreferenceScore, error) {
	result, err := p.completeTemplate(ctx, OpPreferenceScore, map[string]string{
		"preferences": preferences,
		"title":       title,
		"content":     textutil.Clean(content, p.maxContentChars),
	}, shortAnswerOptions)
	if err != nil {
		return PreferenceScore{}, err
	}
	score, err := parsePreferenceScore(result)
	return score, unusable(err)
}

// parsePreferenceScore reads {"score":n,"skipped":bool}. The prompt lives in
// Langfuse (ADR-0011), so until its JSON version is promoted the old version's
// bare digit still arrives; it reads as not skipped.
func parsePreferenceScore(result string) (PreferenceScore, error) {
	body := extractJSON(result)
	if !strings.HasPrefix(body, "{") {
		score, err := parseScore(body)
		return PreferenceScore{Score: score}, err
	}
	var answer struct {
		Score   *int `json:"score"`
		Skipped bool `json:"skipped"`
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		return PreferenceScore{}, fmt.Errorf("decode preference score: %w", err)
	}
	if answer.Score == nil {
		return PreferenceScore{}, fmt.Errorf("preference score has no score")
	}
	if *answer.Score < 1 || *answer.Score > 5 {
		return PreferenceScore{}, fmt.Errorf("score out of range: %d", *answer.Score)
	}
	return PreferenceScore{Score: *answer.Score, Skipped: answer.Skipped}, nil
}

// preferenceRegenOptions leave room for the whole profile (preferences.MaxBytes
// is 8 KiB, roughly 2,500 tokens) without a reasoning trace.
var preferenceRegenOptions = callOptions{MaxCompletionTokens: 4096, DisableThinking: true}

// markdownFenceRe matches a response wrapped in a single Markdown code fence.
var markdownFenceRe = regexp.MustCompile("(?s)^```(?:markdown|md)?\\s*(.*?)\\s*```$")

// RegeneratePreferences rewrites the whole PREFERENCES.md from the current
// profile and rendered Reader evidence. The caller validates the result.
func (p *CloudflareProvider) RegeneratePreferences(ctx context.Context, current, evidence string) (string, error) {
	return p.regeneratePreferences(ctx, preferenceRegenInput(current, evidence))
}

// RevisePreferences asks for the profile again, with the same prompt and
// evidence, after the caller rejected an answer: rejected is that answer and
// reason the rule it broke.
func (p *CloudflareProvider) RevisePreferences(ctx context.Context, current, evidence, rejected, reason string) (string, error) {
	return p.regeneratePreferences(ctx, preferenceRegenInput(current, evidence)+
		"\n\nYour previous answer was rejected: "+reason+
		"\nCorrect that and keep to every other rule. To make room in a full section, merge bullets that overlap or leave out one you added. Return the whole profile again."+
		"\n\nYour previous answer:\n"+rejected)
}

func preferenceRegenInput(current, evidence string) string {
	return "Current PREFERENCES.md:\n" + current + "\n\nEvidence, strongest first:\n" + evidence
}

func (p *CloudflareProvider) regeneratePreferences(ctx context.Context, userPrompt string) (string, error) {
	result, err := p.completeWith(ctx, OpPreferenceRegen, DefaultPrompts[OpPreferenceRegen], userPrompt, preferenceRegenOptions)
	if err != nil {
		return "", err
	}
	result = strings.TrimSpace(result)
	if m := markdownFenceRe.FindStringSubmatch(result); len(m) == 2 {
		result = m[1]
	}
	return result, nil
}

func parseScore(result string) (int, error) {
	score, err := strconv.Atoi(strings.TrimSpace(result))
	if err != nil {
		return 0, err
	}
	if score < 1 || score > 5 {
		return 0, fmt.Errorf("score out of range: %d", score)
	}
	return score, nil
}
