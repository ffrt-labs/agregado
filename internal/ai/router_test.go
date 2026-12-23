package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

// recorded is one request a stub provider received.
type recorded struct {
	path   string
	header http.Header
	body   map[string]any
}

// stubProvider answers every request with status and body and records it.
func stubProvider(t *testing.T, status int, body string) (*httptest.Server, *[]recorded) {
	t.Helper()
	var calls []recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var decoded map[string]any
		_ = json.Unmarshal(data, &decoded)
		calls = append(calls, recorded{path: r.URL.Path, header: r.Header.Clone(), body: decoded})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

const (
	workersAIAnswer     = `{"success":true,"result":{"choices":[{"message":{"content":"from workers ai"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2}}}`
	workersAIOutOfQuota = `{"success":false,"errors":[{"code":4006,"message":"you have used up your daily free allocation of 10,000 neurons"}]}`
	openAIAnswer        = `{"choices":[{"message":{"content":"from openrouter"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":3}}`
)

func TestRouterFallsBackWhenThePrimaryIsOutOfQuota(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusOK} {
		cf, _ := stubProvider(t, status, workersAIOutOfQuota)
		or, orCalls := stubProvider(t, http.StatusOK, openAIAnswer)
		router, err := NewRouter(RouterConfig{
			Chat:                "@cf/google/gemma-4-26b-a4b-it|openrouter:google/gemma-3-27b-it",
			CloudflareAccountID: "acct", CloudflareAPIToken: "cf-token", OpenRouterAPIKey: "or-key",
			BaseURLs: map[string]string{ProviderCloudflare: cf.URL, ProviderOpenRouter: or.URL},
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := router.Chat(context.Background(), Call{Operation: OpStoryMatch}, ChatRequest{System: "s", User: "u", MaxTokens: 32, DisableThinking: true})
		if err != nil {
			t.Fatalf("status %d: %v", status, err)
		}
		if got.Content != "from openrouter" || got.Served != (Target{ProviderOpenRouter, "google/gemma-3-27b-it"}) {
			t.Errorf("status %d: got %+v, want the fallback's answer", status, got)
		}
		if len(*orCalls) != 1 || (*orCalls)[0].body["model"] != "google/gemma-3-27b-it" {
			t.Errorf("fallback calls = %+v", *orCalls)
		}
	}
}

func TestRouterDoesNotFallBackOnOtherFailures(t *testing.T) {
	cf, _ := stubProvider(t, http.StatusInternalServerError, `{"success":false,"errors":[{"code":3040,"message":"capacity"}]}`)
	or, orCalls := stubProvider(t, http.StatusOK, openAIAnswer)
	router, err := NewRouter(RouterConfig{
		Chat:                "@cf/a|openrouter:b",
		CloudflareAccountID: "acct", CloudflareAPIToken: "t", OpenRouterAPIKey: "k",
		BaseURLs: map[string]string{ProviderCloudflare: cf.URL, ProviderOpenRouter: or.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := router.Chat(context.Background(), Call{Operation: OpCategorize}, ChatRequest{System: "s", User: "u"}); err == nil {
		t.Fatal("a failed primary returned no error")
	}
	if len(*orCalls) != 0 {
		t.Errorf("fallback called on a non-quota failure: %+v", *orCalls)
	}
}

func TestRouterSendsAnOperationToItsOverride(t *testing.T) {
	cf, cfCalls := stubProvider(t, http.StatusOK, workersAIAnswer)
	or, orCalls := stubProvider(t, http.StatusOK, openAIAnswer)
	router, err := NewRouter(RouterConfig{
		Chat:                "@cf/default",
		Operations:          "story_match=openrouter:judge",
		CloudflareAccountID: "acct", CloudflareAPIToken: "t", OpenRouterAPIKey: "k",
		BaseURLs: map[string]string{ProviderCloudflare: cf.URL, ProviderOpenRouter: or.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := router.Chat(context.Background(), Call{Operation: OpStoryMatch}, ChatRequest{User: "u"}); got.Content != "from openrouter" {
		t.Errorf("story_match answered %q, want its override's", got.Content)
	}
	if got, _ := router.Chat(context.Background(), Call{Operation: OpCategorize}, ChatRequest{User: "u"}); got.Content != "from workers ai" {
		t.Errorf("categorize answered %q, want the default route's", got.Content)
	}
	if len(*cfCalls) != 1 || (*cfCalls)[0].path != "/accounts/acct/ai/run/@cf/default" {
		t.Errorf("workers ai calls = %+v", *cfCalls)
	}
	if len(*orCalls) != 1 {
		t.Errorf("openrouter calls = %d, want 1", len(*orCalls))
	}
}

func TestOpenAICompatibleChatRequest(t *testing.T) {
	srv, calls := stubProvider(t, http.StatusOK, openAIAnswer)
	router, err := NewRouter(RouterConfig{
		Chat:          "openai:my-model",
		OpenAIBaseURL: srv.URL + "/v1", OpenAIAPIKey: "sk-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := router.Chat(context.Background(), Call{Operation: OpCategorize}, ChatRequest{System: "sys", User: "usr", MaxTokens: 32, DisableThinking: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != "from openrouter" || got.Usage.Prompt != 11 || got.Usage.Completion != 3 {
		t.Errorf("got %+v", got)
	}
	call := (*calls)[0]
	if call.path != "/v1/chat/completions" || call.header.Get("Authorization") != "Bearer sk-test" {
		t.Errorf("request = %s %v", call.path, call.header)
	}
	if call.body["model"] != "my-model" || call.body["max_tokens"] != float64(32) {
		t.Errorf("body = %v", call.body)
	}
	// A generic endpoint may reject fields it does not know: only OpenRouter
	// is told to skip reasoning.
	if _, ok := call.body["reasoning"]; ok {
		t.Errorf("generic OpenAI-compatible body carries reasoning: %v", call.body)
	}
	msgs, _ := call.body["messages"].([]any)
	if len(msgs) != 2 {
		t.Errorf("messages = %v", call.body["messages"])
	}
}

func TestOpenRouterChatTurnsReasoningOff(t *testing.T) {
	srv, calls := stubProvider(t, http.StatusOK, openAIAnswer)
	router, err := NewRouter(RouterConfig{Chat: "openrouter:m", OpenRouterAPIKey: "k", BaseURLs: map[string]string{ProviderOpenRouter: srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := router.Chat(context.Background(), Call{Operation: OpCategorize}, ChatRequest{User: "u", DisableThinking: true}); err != nil {
		t.Fatal(err)
	}
	if got := (*calls)[0].body["reasoning"]; !reflect.DeepEqual(got, map[string]any{"enabled": false}) {
		t.Errorf("reasoning = %v, want {enabled: false}", got)
	}
}

func TestOpenAICompatibleTruncatedAnswerIsAnError(t *testing.T) {
	srv, _ := stubProvider(t, http.StatusOK, `{"choices":[{"message":{"content":"ye"},"finish_reason":"length"}],"usage":{"prompt_tokens":1,"completion_tokens":32}}`)
	router, _ := NewRouter(RouterConfig{Chat: "openrouter:m", OpenRouterAPIKey: "k", BaseURLs: map[string]string{ProviderOpenRouter: srv.URL}})
	if _, err := router.Chat(context.Background(), Call{Operation: OpCategorize}, ChatRequest{User: "u"}); err == nil {
		t.Error("a truncated answer was accepted")
	}
}

func TestAnthropicChatRequest(t *testing.T) {
	srv, calls := stubProvider(t, http.StatusOK, `{"content":[{"type":"text","text":"no"}],"stop_reason":"end_turn","usage":{"input_tokens":40,"output_tokens":1}}`)
	router, err := NewRouter(RouterConfig{Chat: "anthropic:claude-haiku-4-5", AnthropicAPIKey: "ak", BaseURLs: map[string]string{ProviderAnthropic: srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := router.Chat(context.Background(), Call{Operation: OpStoryMatch}, ChatRequest{System: "sys", User: "usr", MaxTokens: 32, DisableThinking: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != "no" || got.Usage.Prompt != 40 || got.Usage.Completion != 1 {
		t.Errorf("got %+v", got)
	}
	call := (*calls)[0]
	if call.path != "/v1/messages" || call.header.Get("x-api-key") != "ak" || call.header.Get("anthropic-version") == "" {
		t.Errorf("request = %s %v", call.path, call.header)
	}
	if call.body["system"] != "sys" || call.body["max_tokens"] != float64(32) || call.body["model"] != "claude-haiku-4-5" {
		t.Errorf("body = %v", call.body)
	}
}

func TestAnthropicRateLimitFallsBack(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, 529} {
		an, _ := stubProvider(t, status, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)
		cf, _ := stubProvider(t, http.StatusOK, workersAIAnswer)
		router, _ := NewRouter(RouterConfig{
			Chat:            "anthropic:claude|cloudflare:@cf/x",
			AnthropicAPIKey: "ak", CloudflareAccountID: "a", CloudflareAPIToken: "t",
			BaseURLs: map[string]string{ProviderAnthropic: an.URL, ProviderCloudflare: cf.URL},
		})
		got, err := router.Chat(context.Background(), Call{Operation: OpStoryMatch}, ChatRequest{User: "u"})
		if err != nil || got.Content != "from workers ai" {
			t.Errorf("status %d: got %+v, %v; want the fallback's answer", status, got, err)
		}
	}
}

func TestWorkersAIEmbeddings(t *testing.T) {
	srv, calls := stubProvider(t, http.StatusOK, `{"success":true,"result":{"shape":[2,3],"data":[[0.1,0.2,0.3],[0.4,0.5,0.6]],"pooling":"cls"}}`)
	router, err := NewRouter(RouterConfig{Chat: "@cf/chat", Embedding: "@cf/baai/bge-m3", CloudflareAccountID: "acct", CloudflareAPIToken: "t",
		BaseURLs: map[string]string{ProviderCloudflare: srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := router.Embed(context.Background(), []string{"eins", "one"})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]float32{{0.1, 0.2, 0.3}, {0.4, 0.5, 0.6}}
	if !reflect.DeepEqual(got.Vectors, want) || got.Model != "cloudflare:@cf/baai/bge-m3" {
		t.Errorf("got %+v", got)
	}
	call := (*calls)[0]
	if call.path != "/accounts/acct/ai/run/@cf/baai/bge-m3" || !reflect.DeepEqual(call.body["text"], []any{"eins", "one"}) {
		t.Errorf("request = %s %v", call.path, call.body)
	}
}

func TestOpenAICompatibleEmbeddingsKeepInputOrder(t *testing.T) {
	srv, calls := stubProvider(t, http.StatusOK, `{"data":[{"index":1,"embedding":[2,2]},{"index":0,"embedding":[1,1]}],"usage":{"prompt_tokens":4}}`)
	router, err := NewRouter(RouterConfig{Chat: "openai:c", Embedding: "openai:text-embedding-3-small", OpenAIBaseURL: srv.URL, OpenAIAPIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := router.Embed(context.Background(), []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Vectors, [][]float32{{1, 1}, {2, 2}}) || got.Model != "openai:text-embedding-3-small" {
		t.Errorf("got %+v", got)
	}
	if call := (*calls)[0]; call.path != "/embeddings" || !reflect.DeepEqual(call.body["input"], []any{"a", "b"}) {
		t.Errorf("request = %s %v", call.path, call.body)
	}
}

func TestEmbeddingFallbackReportsTheModelThatServed(t *testing.T) {
	cf, _ := stubProvider(t, http.StatusTooManyRequests, workersAIOutOfQuota)
	or, _ := stubProvider(t, http.StatusOK, `{"data":[{"index":0,"embedding":[1]}]}`)
	router, err := NewRouter(RouterConfig{Chat: "@cf/c", Embedding: "@cf/baai/bge-m3|openrouter:baai/bge-m3",
		CloudflareAccountID: "a", CloudflareAPIToken: "t", OpenRouterAPIKey: "k",
		BaseURLs: map[string]string{ProviderCloudflare: cf.URL, ProviderOpenRouter: or.URL}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := router.Embed(context.Background(), []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	// Vectors from different models are not comparable, so the caller must
	// know which one made these.
	if got.Model != "openrouter:baai/bge-m3" {
		t.Errorf("model = %q, want the fallback's", got.Model)
	}
}

func TestNewRouterRejectsUnusableRoutes(t *testing.T) {
	tests := map[string]RouterConfig{
		"no chat route":              {CloudflareAccountID: "a", CloudflareAPIToken: "t"},
		"provider without a key":     {Chat: "openrouter:m"},
		"cloudflare without account": {Chat: "@cf/m"},
		"anthropic has no embedding": {Chat: "anthropic:c", Embedding: "anthropic:c", AnthropicAPIKey: "k"},
		"openai without a base url":  {Chat: "openai:m", OpenAIAPIKey: "k"},
		"bad override":               {Chat: "@cf/m", CloudflareAccountID: "a", CloudflareAPIToken: "t", Operations: "story_match=openrouter:x"},
	}
	for name, cfg := range tests {
		if _, err := NewRouter(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRouterEmbeddingIsOptional(t *testing.T) {
	router, err := NewRouter(RouterConfig{Chat: "@cf/m", CloudflareAccountID: "a", CloudflareAPIToken: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if router.Embeds() {
		t.Error("Embeds() with no embedding route")
	}
	if _, err := router.Embed(context.Background(), []string{"x"}); err == nil || !strings.Contains(err.Error(), "embedding") {
		t.Errorf("Embed without a route: %v", err)
	}
}

func TestRouterCountsNoFallbackWhenThePrimaryAnswers(t *testing.T) {
	var fallbackHits atomic.Int32
	cf, _ := stubProvider(t, http.StatusOK, workersAIAnswer)
	or := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fallbackHits.Add(1) }))
	defer or.Close()
	router, _ := NewRouter(RouterConfig{Chat: "@cf/a|openrouter:b", CloudflareAccountID: "a", CloudflareAPIToken: "t", OpenRouterAPIKey: "k",
		BaseURLs: map[string]string{ProviderCloudflare: cf.URL, ProviderOpenRouter: or.URL}})
	got, err := router.Chat(context.Background(), Call{Operation: OpCategorize}, ChatRequest{User: "u"})
	if err != nil || got.Served != (Target{ProviderCloudflare, "@cf/a"}) || fallbackHits.Load() != 0 {
		t.Errorf("got %+v, %v, fallback hits %d", got, err, fallbackHits.Load())
	}
}

func TestProviderCallsGoThroughTheRouterAndRecordTheServedModel(t *testing.T) {
	cf, _ := stubProvider(t, http.StatusTooManyRequests, workersAIOutOfQuota)
	or, orCalls := stubProvider(t, http.StatusOK, `{"choices":[{"message":{"content":"4"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":1}}`)
	router, err := NewRouter(RouterConfig{
		Chat:                "@cf/model|openrouter:fallback-model",
		CloudflareAccountID: "acct", CloudflareAPIToken: "t", OpenRouterAPIKey: "k",
		BaseURLs: map[string]string{ProviderCloudflare: cf.URL, ProviderOpenRouter: or.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	run := newRun(t, nil, WithRouter(router))
	run.score(t)
	if len(*orCalls) != 1 {
		t.Fatalf("fallback calls = %d, want 1", len(*orCalls))
	}
	if got := run.generation(t)["gen_ai.request.model"]; got != "fallback-model" {
		t.Errorf("generation model = %q, want the model that served", got)
	}
}

// Offline is true only when no route, primary or fallback, chat or
// embedding, can reach a real provider: the server's dev-safe signal (#262).
func TestRouterIsOfflineOnlyWhenEveryRouteIsFake(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg     RouterConfig
		offline bool
	}{
		"all fake":           {RouterConfig{Chat: "fake:chat", Embedding: "fake:embed", Operations: "write_up=fake:w|fake:x"}, true},
		"no embedding route": {RouterConfig{Chat: "fake:chat"}, true},
		"real chat":          {RouterConfig{Chat: "@cf/m", Embedding: "fake:embed", CloudflareAccountID: "a", CloudflareAPIToken: "t"}, false},
		"real embedding":     {RouterConfig{Chat: "fake:chat", Embedding: "@cf/e", CloudflareAccountID: "a", CloudflareAPIToken: "t"}, false},
		"real override":      {RouterConfig{Chat: "fake:chat", Operations: "story_match=openrouter:j", OpenRouterAPIKey: "k"}, false},
		"real fallback":      {RouterConfig{Chat: "fake:chat|openrouter:j", OpenRouterAPIKey: "k"}, false},
		"real embedding op":  {RouterConfig{Chat: "fake:chat", Embedding: "fake:embed", Operations: "embedding=openrouter:e", OpenRouterAPIKey: "k"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			router, err := NewRouter(tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if got := router.Offline(); got != tc.offline {
				t.Errorf("Offline() = %v; want %v", got, tc.offline)
			}
		})
	}
}
