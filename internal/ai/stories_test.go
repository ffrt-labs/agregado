package ai

import (
	"context"
	"math"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestEmbedReturnsVectorsWithTheModelThatMadeThem(t *testing.T) {
	cf, _ := stubProvider(t, http.StatusOK, `{"success":true,"result":{"shape":[1,2],"data":[[0.5,0.25]]}}`)
	router, err := NewRouter(RouterConfig{Chat: "@cf/chat", Embedding: "@cf/baai/bge-m3", CloudflareAccountID: "a", CloudflareAPIToken: "t",
		BaseURLs: map[string]string{ProviderCloudflare: cf.URL}})
	if err != nil {
		t.Fatal(err)
	}
	p := NewCloudflareProvider("a", "t", "@cf/chat", 0, 0, nil, WithRouter(router))
	got, err := p.Embed(context.Background(), "Bundestag beschließt Gesetz")
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "cloudflare:@cf/baai/bge-m3" || !reflect.DeepEqual(got.Vector, []float32{0.5, 0.25}) {
		t.Errorf("got %+v", got)
	}
}

func TestSameEventReadsTheModelsYesOrNo(t *testing.T) {
	tests := []struct {
		answer string
		want   bool
	}{
		{"yes", true}, {"Yes.", true}, {" YES\n", true},
		{"no", false}, {"No.", false},
	}
	for _, tt := range tests {
		run := newRun(t, nil)
		run.stub.answer = tt.answer
		got, err := run.provider.SameEvent(context.Background(),
			EventReport{Title: "Bundestag beschließt Heizungsgesetz", Summary: `{"kind":"news","claims":["Der Bundestag hat das Gesetz beschlossen."],"entities":["Bundestag"]}`, Published: "2026-12-08"},
			EventReport{Title: "German parliament passes heating law", Summary: "German parliament passes heating law. The Bundestag voted on Friday.", Published: "2026-12-08"})
		if err != nil {
			t.Fatalf("%q: %v", tt.answer, err)
		}
		if got != tt.want {
			t.Errorf("%q: got %v, want %v", tt.answer, got, tt.want)
		}
		_, user := run.stub.messages()
		// The model reads claims as text, not the stored JSON.
		if !strings.Contains(user, "news: Der Bundestag hat das Gesetz beschlossen.") || !strings.Contains(user, "German parliament passes heating law") {
			t.Errorf("user message = %q", user)
		}
	}
}

func TestSameEventRejectsAnAnswerThatIsNeither(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "maybe"
	if _, err := run.provider.SameEvent(context.Background(), EventReport{Title: "a"}, EventReport{Title: "b"}); err == nil {
		t.Error("an answer that is neither yes nor no was accepted")
	}
}

func TestSameEventIsAShortAnswerCallWithThinkingOff(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "no"
	if _, err := run.provider.SameEvent(context.Background(), EventReport{Title: "a"}, EventReport{Title: "b"}); err != nil {
		t.Fatal(err)
	}
	if got := run.generationOf(t, OpSameEvent)["gen_ai.request.max_tokens"]; got != "32" {
		t.Errorf("max tokens = %q, want 32", got)
	}
}

func TestBGEM3EmbeddingsArePriced(t *testing.T) {
	got, ok := usage{Prompt: 1_000_000}.neurons("@cf/baai/bge-m3")
	if !ok || math.Abs(got-1075) > 1e-9 {
		t.Errorf("got %v %v, want 1075 neurons per million tokens", got, ok)
	}
}
