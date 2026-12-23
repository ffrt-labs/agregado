package ai

import (
	"reflect"
	"testing"
)

func TestParseRouteReadsProviderModelAndFallback(t *testing.T) {
	tests := []struct {
		spec string
		want Route
	}{
		// A bare model id is Workers AI's, as AI_MODEL always was.
		{"@cf/google/gemma-4-26b-a4b-it", Route{Primary: Target{"cloudflare", "@cf/google/gemma-4-26b-a4b-it"}}},
		{"openrouter:google/gemma-3-27b-it:free", Route{Primary: Target{"openrouter", "google/gemma-3-27b-it:free"}}},
		{"cloudflare:@cf/baai/bge-m3 | openai:text-embedding-3-small", Route{
			Primary:  Target{"cloudflare", "@cf/baai/bge-m3"},
			Fallback: &Target{"openai", "text-embedding-3-small"},
		}},
		{"anthropic:claude-haiku-4-5|openrouter:anthropic/claude-haiku-4.5", Route{
			Primary:  Target{"anthropic", "claude-haiku-4-5"},
			Fallback: &Target{"openrouter", "anthropic/claude-haiku-4.5"},
		}},
	}
	for _, tt := range tests {
		got, err := ParseRoute(tt.spec)
		if err != nil {
			t.Errorf("ParseRoute(%q): %v", tt.spec, err)
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("ParseRoute(%q) = %+v, want %+v", tt.spec, got, tt.want)
		}
	}
}

func TestParseRouteRejectsEmptyAndOverlongSpecs(t *testing.T) {
	for _, spec := range []string{"", "  ", "openrouter:", "a|b|c", "cloudflare:@cf/x|"} {
		if _, err := ParseRoute(spec); err == nil {
			t.Errorf("ParseRoute(%q) accepted", spec)
		}
	}
}

func TestParseOperationRoutesOverridesPerOperation(t *testing.T) {
	got, err := ParseOperationRoutes("story_match=openrouter:x|cloudflare:@cf/y; embedding = cloudflare:@cf/baai/bge-m3")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Route{
		"story_match": {Primary: Target{"openrouter", "x"}, Fallback: &Target{"cloudflare", "@cf/y"}},
		"embedding":   {Primary: Target{"cloudflare", "@cf/baai/bge-m3"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got, err := ParseOperationRoutes(""); err != nil || len(got) != 0 {
		t.Errorf("empty spec = %v, %v; want no overrides", got, err)
	}
	if _, err := ParseOperationRoutes("story_match"); err == nil {
		t.Error("an override without a route was accepted")
	}
	if _, err := ParseOperationRoutes("no_such_op=cloudflare:@cf/x"); err == nil {
		t.Error("an override for an unknown operation was accepted")
	}
}
