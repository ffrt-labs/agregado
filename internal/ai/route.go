package ai

import (
	"fmt"
	"strings"
)

// Provider names a Backend in a route spec.
const (
	ProviderCloudflare = "cloudflare" // Workers AI's native /ai/run endpoint
	ProviderOpenRouter = "openrouter" // OpenRouter's OpenAI-compatible API
	ProviderAnthropic  = "anthropic"  // Anthropic's Messages API (chat only)
	ProviderOpenAI     = "openai"     // any OpenAI-compatible endpoint (OPENAI_BASE_URL)
	ProviderFake       = "fake"       // offline, deterministic answers (dev and test)
)

var providers = map[string]bool{ProviderCloudflare: true, ProviderOpenRouter: true, ProviderAnthropic: true, ProviderOpenAI: true, ProviderFake: true}

// Target is one model at one provider.
type Target struct {
	Provider, Model string
}

func (t Target) String() string { return t.Provider + ":" + t.Model }

// Route is where an operation's calls go: the primary target, and an optional
// fallback used only when the primary is rate-limited or out of quota.
type Route struct {
	Primary  Target
	Fallback *Target
}

// ParseRoute reads "provider:model", optionally followed by "|provider:model"
// for the fallback. A model with no known provider prefix is Workers AI's, as
// AI_MODEL always was; this also keeps a colon inside a model id (OpenRouter's
// ":free") intact.
func ParseRoute(spec string) (Route, error) {
	parts := strings.Split(spec, "|")
	if len(parts) > 2 {
		return Route{}, fmt.Errorf("route %q: at most one fallback", spec)
	}
	primary, err := parseTarget(parts[0])
	if err != nil {
		return Route{}, fmt.Errorf("route %q: %w", spec, err)
	}
	route := Route{Primary: primary}
	if len(parts) == 2 {
		fallback, err := parseTarget(parts[1])
		if err != nil {
			return Route{}, fmt.Errorf("route %q fallback: %w", spec, err)
		}
		route.Fallback = &fallback
	}
	return route, nil
}

func parseTarget(s string) (Target, error) {
	s = strings.TrimSpace(s)
	t := Target{Provider: ProviderCloudflare, Model: s}
	if p, model, ok := strings.Cut(s, ":"); ok && providers[p] {
		t = Target{Provider: p, Model: strings.TrimSpace(model)}
	}
	if t.Model == "" {
		return Target{}, fmt.Errorf("no model")
	}
	return t, nil
}

// knownOperation reports whether op can be routed: a chat operation with a
// prompt, or the embedding operation.
func knownOperation(op string) bool {
	_, ok := DefaultPrompts[op]
	return ok || op == OpEmbedding
}

// ParseOperationRoutes reads per-operation overrides, AI_OPERATION_MODELS:
// "op=route;op=route", e.g. "story_match=openrouter:x|cloudflare:@cf/y".
func ParseOperationRoutes(spec string) (map[string]Route, error) {
	routes := map[string]Route{}
	for _, entry := range strings.Split(spec, ";") {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		op, routeSpec, ok := strings.Cut(entry, "=")
		op = strings.TrimSpace(op)
		if !ok {
			return nil, fmt.Errorf("operation route %q: want op=provider:model", entry)
		}
		if !knownOperation(op) {
			return nil, fmt.Errorf("operation route %q: unknown operation %q", entry, op)
		}
		route, err := ParseRoute(routeSpec)
		if err != nil {
			return nil, err
		}
		routes[op] = route
	}
	return routes, nil
}
