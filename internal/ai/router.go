package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
)

// The model layer is provider-agnostic (#253): each operation is routed to a
// provider and model by configuration, with an optional fallback when the
// primary is rate-limited or out of quota. Switching providers is a config
// change, never a code change.

// ErrRateLimited marks a provider refusing for rate or quota (HTTP 429,
// Anthropic's 529, Workers AI's 4006 "daily free allocation" error). Only
// this error sends a call to the route's fallback.
var ErrRateLimited = errors.New("rate-limited or out of quota")

// ChatRequest is one chat call: a system and a user message plus the
// generation controls Agregado uses. Zero values leave provider defaults.
type ChatRequest struct {
	System, User string
	// MaxTokens caps generated tokens; 0 leaves it unset (Anthropic requires
	// one, so it gets defaultAnthropicMaxTokens).
	MaxTokens int
	// DisableThinking asks for no reasoning trace where the provider has a
	// switch for it (Workers AI's chat template, OpenRouter). Anthropic's
	// models do not reason unless asked, so nothing is sent.
	DisableThinking bool
}

// Call is what a chat call is for. Operation picks its route; Vars are the
// variables a template operation's messages were compiled from (nil for an
// operation built in Go). A provider sends only the ChatRequest; the
// offline fake answers from the Call.
type Call struct {
	Operation string
	Vars      map[string]string
}

// ChatResult is a chat answer and the target that produced it.
type ChatResult struct {
	Content string
	Usage   usage
	Served  Target
}

// Embeddings are one vector per input text. Model is the Target that made
// them ("provider:model"): vectors from different models are not comparable,
// so it is stored with each vector.
type Embeddings struct {
	Model   string
	Vectors [][]float32
	Usage   usage
}

// backend is one provider's API.
type backend interface {
	chat(ctx context.Context, model string, call Call, req ChatRequest) (string, usage, error)
	embed(ctx context.Context, model string, texts []string) ([][]float32, usage, error)
}

// RouterConfig is the model layer's configuration (internal/config's AI).
// Chat is the default route of every chat operation; Operations overrides it
// per operation (ParseOperationRoutes); Embedding is the embedding route, ""
// for none. A provider is usable only with its credentials; the fake
// provider needs none.
type RouterConfig struct {
	Chat, Embedding, Operations string

	CloudflareAccountID, CloudflareAPIToken string
	OpenRouterAPIKey                        string
	AnthropicAPIKey                         string
	OpenAIBaseURL, OpenAIAPIKey             string

	Timeout time.Duration
	// BaseURLs overrides a provider's API root (tests use httptest stubs).
	BaseURLs map[string]string
}

// Router sends each operation's calls to its route.
type Router struct {
	backends  map[string]backend
	chat      Route
	ops       map[string]Route
	embedding *Route
}

const (
	defaultOpenRouterBaseURL = "https://openrouter.ai/api/v1"
	defaultAnthropicBaseURL  = "https://api.anthropic.com"
)

// NewRouter builds the Router and checks that every route can be served: its
// providers have credentials and support the call (Anthropic has no
// embeddings). A bad configuration fails at boot, not on the first call.
func NewRouter(cfg RouterConfig) (*Router, error) {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}
	client := &http.Client{Timeout: timeout}
	base := func(provider, fallback string) string {
		if u := cfg.BaseURLs[provider]; u != "" {
			return strings.TrimRight(u, "/")
		}
		return strings.TrimRight(fallback, "/")
	}
	backends := map[string]backend{ProviderFake: fake{}}
	if cfg.CloudflareAccountID != "" && cfg.CloudflareAPIToken != "" {
		backends[ProviderCloudflare] = &workersAI{baseURL: base(ProviderCloudflare, DefaultBaseURL), accountID: cfg.CloudflareAccountID, token: cfg.CloudflareAPIToken, client: client}
	}
	if cfg.OpenRouterAPIKey != "" {
		backends[ProviderOpenRouter] = &openAICompatible{baseURL: base(ProviderOpenRouter, defaultOpenRouterBaseURL), apiKey: cfg.OpenRouterAPIKey, client: client, reasoningSwitch: true}
	}
	if cfg.AnthropicAPIKey != "" {
		backends[ProviderAnthropic] = &anthropic{baseURL: base(ProviderAnthropic, defaultAnthropicBaseURL), apiKey: cfg.AnthropicAPIKey, client: client}
	}
	if cfg.OpenAIAPIKey != "" && base(ProviderOpenAI, cfg.OpenAIBaseURL) != "" {
		backends[ProviderOpenAI] = &openAICompatible{baseURL: base(ProviderOpenAI, cfg.OpenAIBaseURL), apiKey: cfg.OpenAIAPIKey, client: client}
	}

	r := &Router{backends: backends}
	var err error
	if r.chat, err = ParseRoute(cfg.Chat); err != nil {
		return nil, fmt.Errorf("AI_MODEL: %w", err)
	}
	if r.ops, err = ParseOperationRoutes(cfg.Operations); err != nil {
		return nil, fmt.Errorf("AI_OPERATION_MODELS: %w", err)
	}
	if strings.TrimSpace(cfg.Embedding) != "" {
		route, err := ParseRoute(cfg.Embedding)
		if err != nil {
			return nil, fmt.Errorf("AI_EMBEDDING_MODEL: %w", err)
		}
		r.embedding = &route
	}
	if embedding, ok := r.ops[OpEmbedding]; ok {
		r.embedding = &embedding
		delete(r.ops, OpEmbedding)
	}
	check := func(what string, route Route, embeds bool) error {
		targets := []Target{route.Primary}
		if route.Fallback != nil {
			targets = append(targets, *route.Fallback)
		}
		for _, t := range targets {
			if _, ok := backends[t.Provider]; !ok {
				return fmt.Errorf("%s routes to %s, which has no credentials configured", what, t)
			}
			if embeds && t.Provider == ProviderAnthropic {
				return fmt.Errorf("%s routes to %s, which has no embeddings API", what, t)
			}
		}
		return nil
	}
	if err := check("AI_MODEL", r.chat, false); err != nil {
		return nil, err
	}
	for op, route := range r.ops {
		if err := check("operation "+op, route, false); err != nil {
			return nil, err
		}
	}
	if r.embedding != nil {
		if err := check("AI_EMBEDDING_MODEL", *r.embedding, true); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Route is the route operation's calls take.
func (r *Router) Route(operation string) Route {
	if route, ok := r.ops[operation]; ok {
		return route
	}
	return r.chat
}

// Chat makes one chat call for call.Operation, on its fallback if the
// primary is rate-limited.
func (r *Router) Chat(ctx context.Context, call Call, req ChatRequest) (ChatResult, error) {
	route := r.Route(call.Operation)
	var result ChatResult
	served, err := r.attempt(ctx, call.Operation, route, func(t Target) error {
		var err error
		result.Content, result.Usage, err = r.backends[t.Provider].chat(ctx, t.Model, call, req)
		return err
	})
	result.Served = served
	if err != nil {
		result.Content = ""
	}
	return result, unusable(err)
}

// Embeds reports whether an embedding route is configured.
func (r *Router) Embeds() bool { return r.embedding != nil }

// Offline reports whether every route, primaries and fallbacks, chat and
// embedding, is the fake provider, so no model call leaves the machine. It
// backs the server's dev-safe signal, which the seed checks (#262).
func (r *Router) Offline() bool {
	routes := []Route{r.chat}
	for _, route := range r.ops {
		routes = append(routes, route)
	}
	if r.embedding != nil {
		routes = append(routes, *r.embedding)
	}
	for _, route := range routes {
		if route.Primary.Provider != ProviderFake || (route.Fallback != nil && route.Fallback.Provider != ProviderFake) {
			return false
		}
	}
	return true
}

// Embed embeds texts on the embedding route, on its fallback if the primary
// is rate-limited. The result names the model that served.
func (r *Router) Embed(ctx context.Context, texts []string) (Embeddings, error) {
	if r.embedding == nil {
		return Embeddings{}, errors.New("ai: no embedding route configured (AI_EMBEDDING_MODEL)")
	}
	var out Embeddings
	served, err := r.attempt(ctx, OpEmbedding, *r.embedding, func(t Target) error {
		vectors, used, err := r.backends[t.Provider].embed(ctx, t.Model, texts)
		if err != nil {
			return err
		}
		if len(vectors) != len(texts) {
			return fmt.Errorf("%s returned %d embeddings for %d texts", t, len(vectors), len(texts))
		}
		out = Embeddings{Vectors: vectors, Usage: used}
		return nil
	})
	out.Model = served.String()
	return out, unusable(err)
}

// unusable marks an error about what a model answered, for Evidence. One that
// already says the call itself failed is left alone. Whether the prompt or
// the model is at fault can't be told.
func unusable(err error) error {
	return evidence.MarkDefault(err, evidence.ModelAnswerUnusable, evidence.Unknown)
}

// attempt runs call on the primary, then on the fallback if the primary was
// rate-limited. It returns the target that served (or failed last).
func (r *Router) attempt(ctx context.Context, operation string, route Route, call func(Target) error) (Target, error) {
	err := call(route.Primary)
	if err == nil || route.Fallback == nil || !errors.Is(err, ErrRateLimited) {
		return route.Primary, err
	}
	slog.Warn("ai: primary rate-limited, using the fallback", "component", "ai", "operation", operation,
		"primary", route.Primary.String(), "fallback", route.Fallback.String(), "err", err)
	if ctx.Err() != nil {
		return route.Primary, err
	}
	return *route.Fallback, call(*route.Fallback)
}

// post sends a JSON body and returns the response status and body.
func post(ctx context.Context, client *http.Client, url string, header map[string]string, body any) (int, []byte, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, evidence.Mark(err, evidence.ModelCallFailed, evidence.Dependency)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	return resp.StatusCode, out, evidence.Mark(err, evidence.ModelCallFailed, evidence.Dependency)
}

// httpError turns a non-2xx response into an error, marked ErrRateLimited
// for the statuses in rateLimited.
func httpError(provider string, status int, body []byte, rateLimited ...int) error {
	msg := strings.TrimSpace(string(body))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	for _, s := range rateLimited {
		if status == s {
			return rateLimitedError(fmt.Errorf("%s: HTTP %d: %w: %s", provider, status, ErrRateLimited, msg))
		}
	}
	return callFailed(fmt.Errorf("%s: HTTP %d: %s", provider, status, msg), status)
}

// rateLimitedError and callFailed mark a provider's refusal for Evidence.
func rateLimitedError(err error) error {
	return evidence.Mark(err, evidence.ModelRateLimited, evidence.Dependency)
}

func callFailed(err error, status int) error {
	return evidence.Mark(evidence.FromStatus(err, status), evidence.ModelCallFailed, "")
}

// workersAI is Cloudflare Workers AI's native /ai/run endpoint.
type workersAI struct {
	baseURL, accountID, token string
	client                    *http.Client
}

// quotaExceededCode is Workers AI's error for a used-up daily allocation.
const quotaExceededCode = 4006

func (w *workersAI) run(ctx context.Context, model string, body any) ([]byte, error) {
	url := fmt.Sprintf("%s/accounts/%s/ai/run/%s", w.baseURL, w.accountID, model)
	status, data, err := post(ctx, w.client, url, map[string]string{"Authorization": "Bearer " + w.token}, body)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Success bool `json:"success"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(data, &envelope)
	for _, e := range envelope.Errors {
		if e.Code == quotaExceededCode {
			return nil, rateLimitedError(fmt.Errorf("cloudflare AI error %d: %w: %s", e.Code, ErrRateLimited, e.Message))
		}
	}
	if status == http.StatusTooManyRequests {
		return nil, httpError(ProviderCloudflare, status, data, http.StatusTooManyRequests)
	}
	if status >= 300 && !envelope.Success && len(envelope.Errors) > 0 {
		return nil, callFailed(fmt.Errorf("cloudflare AI error: %v", envelope.Errors), status)
	}
	if status >= 300 {
		return nil, httpError(ProviderCloudflare, status, data)
	}
	return data, nil
}

func (w *workersAI) chat(ctx context.Context, model string, _ Call, req ChatRequest) (string, usage, error) {
	body, err := completionRequest(req.System, req.User, callOptions{MaxCompletionTokens: req.MaxTokens, DisableThinking: req.DisableThinking})
	if err != nil {
		return "", usage{}, err
	}
	data, err := w.run(ctx, model, json.RawMessage(body))
	if err != nil {
		return "", usage{}, err
	}
	return decodeCompletion(bytes.NewReader(data))
}

func (w *workersAI) embed(ctx context.Context, model string, texts []string) ([][]float32, usage, error) {
	data, err := w.run(ctx, model, map[string]any{"text": texts})
	if err != nil {
		return nil, usage{}, err
	}
	var result struct {
		Success bool `json:"success"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
		Result struct {
			Data  [][]float32 `json:"data"`
			Usage struct {
				Prompt int `json:"prompt_tokens"`
			} `json:"usage"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, usage{}, fmt.Errorf("decode Workers AI embeddings: %w", err)
	}
	if !result.Success {
		return nil, usage{}, callFailed(fmt.Errorf("cloudflare AI error: %v", result.Errors), http.StatusOK)
	}
	return result.Result.Data, usage{Prompt: result.Result.Usage.Prompt}, nil
}

// openAICompatible is OpenRouter or any OpenAI-compatible API
// ({base}/chat/completions, {base}/embeddings).
type openAICompatible struct {
	baseURL, apiKey string
	client          *http.Client
	// reasoningSwitch sends OpenRouter's reasoning control. A generic
	// endpoint may reject an unknown field, so it gets none.
	reasoningSwitch bool
}

func (o *openAICompatible) header() map[string]string {
	return map[string]string{"Authorization": "Bearer " + o.apiKey}
}

func (o *openAICompatible) chat(ctx context.Context, model string, _ Call, req ChatRequest) (string, usage, error) {
	body := map[string]any{
		"model": model,
		"messages": []Messages{
			{Role: "system", Content: req.System},
			{Role: "user", Content: req.User},
		},
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if req.DisableThinking && o.reasoningSwitch {
		body["reasoning"] = map[string]any{"enabled": false}
	}
	status, data, err := post(ctx, o.client, o.baseURL+"/chat/completions", o.header(), body)
	if err != nil {
		return "", usage{}, err
	}
	if status >= 300 {
		return "", usage{}, httpError(o.name(), status, data, http.StatusTooManyRequests)
	}
	var result struct {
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
		Error *struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", usage{}, fmt.Errorf("decode %s completion: %w", o.name(), err)
	}
	if result.Error != nil {
		// OpenRouter can report an upstream rate limit inside a 200.
		if fmt.Sprint(result.Error.Code) == "429" {
			return "", usage{}, rateLimitedError(fmt.Errorf("%s: %w: %s", o.name(), ErrRateLimited, result.Error.Message))
		}
		return "", usage{}, callFailed(fmt.Errorf("%s error: %s", o.name(), result.Error.Message), http.StatusOK)
	}
	used := usage{Prompt: result.Usage.Prompt, Completion: result.Usage.Completion}
	if len(result.Choices) == 0 {
		return "", used, fmt.Errorf("%s returned no choices", o.name())
	}
	if result.Choices[0].FinishReason == "length" {
		return "", used, fmt.Errorf("%s response truncated at the token cap (%d completion tokens)", o.name(), used.Completion)
	}
	return result.Choices[0].Message.Content, used, nil
}

func (o *openAICompatible) embed(ctx context.Context, model string, texts []string) ([][]float32, usage, error) {
	status, data, err := post(ctx, o.client, o.baseURL+"/embeddings", o.header(), map[string]any{"model": model, "input": texts})
	if err != nil {
		return nil, usage{}, err
	}
	if status >= 300 {
		return nil, usage{}, httpError(o.name(), status, data, http.StatusTooManyRequests)
	}
	var result struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			Prompt int `json:"prompt_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, usage{}, fmt.Errorf("decode %s embeddings: %w", o.name(), err)
	}
	sort.SliceStable(result.Data, func(i, j int) bool { return result.Data[i].Index < result.Data[j].Index })
	vectors := make([][]float32, len(result.Data))
	for i, d := range result.Data {
		vectors[i] = d.Embedding
	}
	return vectors, usage{Prompt: result.Usage.Prompt}, nil
}

func (o *openAICompatible) name() string {
	if o.reasoningSwitch {
		return ProviderOpenRouter
	}
	return ProviderOpenAI
}

// anthropic is Anthropic's Messages API. It has no embeddings.
type anthropic struct {
	baseURL, apiKey string
	client          *http.Client
}

// defaultAnthropicMaxTokens fills Anthropic's required max_tokens when the
// operation sets no cap.
const defaultAnthropicMaxTokens = 4096

// anthropicOverloaded is Anthropic's "overloaded" status, retried on the
// fallback like a rate limit.
const anthropicOverloaded = 529

func (a *anthropic) chat(ctx context.Context, model string, _ Call, req ChatRequest) (string, usage, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultAnthropicMaxTokens
	}
	body := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"system":     req.System,
		"messages":   []Messages{{Role: "user", Content: req.User}},
	}
	status, data, err := post(ctx, a.client, a.baseURL+"/v1/messages",
		map[string]string{"x-api-key": a.apiKey, "anthropic-version": "2023-06-01"}, body)
	if err != nil {
		return "", usage{}, err
	}
	if status >= 300 {
		return "", usage{}, httpError(ProviderAnthropic, status, data, http.StatusTooManyRequests, anthropicOverloaded)
	}
	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", usage{}, fmt.Errorf("decode anthropic message: %w", err)
	}
	used := usage{Prompt: result.Usage.Input, Completion: result.Usage.Output}
	if result.StopReason == "max_tokens" {
		return "", used, fmt.Errorf("anthropic response truncated at the token cap (%d output tokens)", used.Completion)
	}
	var text strings.Builder
	for _, c := range result.Content {
		if c.Type == "text" {
			text.WriteString(c.Text)
		}
	}
	return text.String(), used, nil
}

func (a *anthropic) embed(context.Context, string, []string) ([][]float32, usage, error) {
	return nil, usage{}, errors.New("anthropic has no embeddings API")
}
