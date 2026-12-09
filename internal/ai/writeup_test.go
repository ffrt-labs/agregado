package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/writeups"
)

func writeUpInput() writeups.Input {
	return writeups.Input{
		Articles: []writeups.InputArticle{
			{Ref: "A1", ArticleID: "dw-1", Source: "DW", Title: "Bundestag beschließt Heizungsgesetz", Published: "2026-12-08", Content: "Der Bundestag hat das Gesetz beschlossen."},
			{Ref: "A2", ArticleID: "nyt-1", Source: "NYT", Title: "German parliament passes heating law", Content: "Lawmakers passed the bill."},
		},
		Images: []writeups.InputImage{{Ref: "I1", ArticleRef: "A2", URL: "https://nyt.com/img.jpg", Alt: "The Bundestag"}},
	}
}

func TestWriteUpReadsTheDraftTheModelWrote(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "```json\n" + `{"summary":[[{"text":"The Bundestag passed the law.","cites":["A1","A2"]}]],
		"highlights":[{"title":"The vote","text":"It passed.","cites":["A2"]}],
		"quote":null,"perspectives":[],"timeline":[],"images":["I1"]}` + "\n```"
	draft, err := run.provider.WriteUp(context.Background(), writeUpInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(draft.Summary) != 1 || draft.Summary[0][0].Cites[1] != "A2" || draft.Highlights[0].Title != "The vote" || draft.Images[0] != "I1" {
		t.Fatalf("draft = %+v", draft)
	}
	// The model reads each Article under its ref with its Source and
	// content, and the images by ref, never the Article ids.
	_, user := run.stub.messages()
	for _, want := range []string{"[A1] DW", "Bundestag beschließt Heizungsgesetz", "Der Bundestag hat das Gesetz beschlossen.", "[A2] NYT", "[I1] from A2", "https://nyt.com/img.jpg"} {
		if !strings.Contains(user, want) {
			t.Errorf("user message lacks %q:\n%s", want, user)
		}
	}
	if strings.Contains(user, "dw-1") {
		t.Error("the model was shown an Article id")
	}
}

func TestWriteUpRejectsAnAnswerThatIsNotADraft(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "The Bundestag passed the law."
	if _, err := run.provider.WriteUp(context.Background(), writeUpInput()); err == nil {
		t.Error("prose was accepted as a draft")
	}
}

func TestWriteUpIsRoutedAndSeededLikeTheOtherOperations(t *testing.T) {
	if _, ok := DefaultTemplate(OpWriteUp); !ok {
		t.Fatal("write_up has no prompt template, so it cannot be seeded in Langfuse")
	}
	routes, err := ParseOperationRoutes("write_up=anthropic:claude-sonnet")
	if err != nil || routes[OpWriteUp].Primary != (Target{ProviderAnthropic, "claude-sonnet"}) {
		t.Fatalf("routes = %+v, %v", routes, err)
	}
	if !strings.Contains(DefaultPrompts[OpWriteUp], "English") {
		t.Error("the prompt must ask for English whatever the Articles' language")
	}
}

func TestWriteUpAsksForALongAnswerWithoutReasoning(t *testing.T) {
	cf, calls := stubProvider(t, http.StatusOK, `{"success":true,"result":{"choices":[{"message":{"content":"{\"summary\":[]}"},"finish_reason":"stop"}]}}`)
	router, err := NewRouter(RouterConfig{Chat: "@cf/chat", CloudflareAccountID: "a", CloudflareAPIToken: "t",
		BaseURLs: map[string]string{ProviderCloudflare: cf.URL}})
	if err != nil {
		t.Fatal(err)
	}
	p := NewCloudflareProvider("a", "t", "@cf/chat", 0, 0, nil, WithRouter(router))
	if _, err := p.WriteUp(context.Background(), writeUpInput()); err != nil {
		t.Fatal(err)
	}
	body := (*calls)[0].body
	if body["max_completion_tokens"].(float64) < 3000 {
		t.Errorf("max_completion_tokens = %v, too few for a Write-up", body["max_completion_tokens"])
	}
	if kw, _ := body["chat_template_kwargs"].(map[string]any); kw["enable_thinking"] != false {
		t.Errorf("thinking not disabled: %v", body)
	}
}
