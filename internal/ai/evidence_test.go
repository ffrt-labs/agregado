package ai

import (
	"context"
	"net/http"
	"testing"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

// Whoever handles a failed model call writes the call's own code and cause.
func TestAFailedModelCallSaysWhoIsAtFault(t *testing.T) {
	const (
		workersAIRefusal = `{"success":false,"errors":[{"code":5000,"message":"no"}]}`
		notJSON          = `{"choices":[{"message":{"content":"Sure!"},"finish_reason":"stop"}]}`
	)
	for _, c := range []struct {
		name, provider string
		status         int
		body           string
		code, cause    string
	}{
		{"quota", ProviderCloudflare, 200, workersAIOutOfQuota, "ai.rate_limited", "dependency"},
		{"rate limit", ProviderCloudflare, 429, workersAIRefusal, "ai.rate_limited", "dependency"},
		{"rate limit", ProviderOpenRouter, 429, `{}`, "ai.rate_limited", "dependency"},
		{"rate limit inside a 200", ProviderOpenRouter, 200, `{"error":{"code":429,"message":"slow down"}}`, "ai.rate_limited", "dependency"},
		{"overloaded", ProviderAnthropic, 529, `{}`, "ai.rate_limited", "dependency"},
		{"provider down", ProviderCloudflare, 502, `<html>`, "ai.call_failed", "dependency"},
		{"provider down, in JSON", ProviderCloudflare, 500, workersAIRefusal, "ai.call_failed", "dependency"},
		{"key expired", ProviderCloudflare, 401, workersAIRefusal, "ai.call_failed", "dependency"},
		{"key expired", ProviderAnthropic, 401, `{}`, "ai.call_failed", "dependency"},
		{"request refused", ProviderCloudflare, 400, workersAIRefusal, "ai.call_failed", "unknown"},
		{"request refused", ProviderOpenRouter, 400, `{}`, "ai.call_failed", "unknown"},
		{"no choices", ProviderOpenRouter, 200, `{}`, "ai.unusable_answer", "unknown"},
		{"not the JSON asked for", ProviderOpenRouter, 200, notJSON, "ai.unusable_answer", "unknown"},
	} {
		t.Run(c.provider+" "+c.name, func(t *testing.T) {
			srv, _ := stubProvider(t, c.status, c.body)
			if r := selectOn(t, c.provider, srv.URL); r.Code != c.code || r.Cause != c.cause {
				t.Errorf("%s, %s; want %s, %s (%s)", r.Code, r.Cause, c.code, c.cause, r.Err)
			}
		})
	}
	t.Run("no answer", func(t *testing.T) {
		srv, _ := stubProvider(t, http.StatusOK, "")
		srv.Close()
		if r := selectOn(t, ProviderOpenRouter, srv.URL); r.Code != "ai.call_failed" || r.Cause != "dependency" {
			t.Errorf("%s, %s", r.Code, r.Cause)
		}
	})
}

// selectOn makes the Digest's select call on a stubbed provider and returns
// the record its failure would leave.
func selectOn(t *testing.T, provider, url string) evidencetest.Record {
	t.Helper()
	router, err := NewRouter(RouterConfig{
		Chat: provider + ":m", CloudflareAccountID: "acct", CloudflareAPIToken: "k", OpenRouterAPIKey: "k", AnthropicAPIKey: "k",
		BaseURLs: map[string]string{provider: url},
	})
	if err != nil {
		t.Fatal(err)
	}
	log := evidencetest.Capture(t)
	_, err = NewCloudflareProvider("acct", "k", "m", 0, 0, nil, WithRouter(router)).
		Select(context.Background(), []digestartifact.Candidate{{Article: digestartifact.Article{ID: "a"}}})
	evidence.Error(context.Background(), evidence.Failure{Code: evidence.DigestBuildFailed, Err: err})
	return log.OneError()
}
