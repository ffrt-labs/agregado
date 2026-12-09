package ai

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestSplitRoundupReadsTheItemsTheModelFound(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "```json\n" + `{"items":[
		{"title":"Go 1.26 released","blurb":"Go 1.26 ships a new GC.","links_to":"https://go.dev/blog/go1.26"},
		{"title":"","blurb":"Postgres 19 beta is out.","links_to":"https://postgresql.org/about/news/19"}
	]}` + "\n```"
	content := "## Go\n[Go 1.26 released](https://go.dev/blog/go1.26): a new GC.\n\n## Postgres\n[Beta](https://postgresql.org/about/news/19)"

	items, err := run.provider.SplitRoundup(context.Background(), "TLDR 2026-12-09", content)
	if err != nil {
		t.Fatal(err)
	}
	want := []RoundupItem{
		{Title: "Go 1.26 released", Blurb: "Go 1.26 ships a new GC.", LinksTo: "https://go.dev/blog/go1.26"},
		{Title: "", Blurb: "Postgres 19 beta is out.", LinksTo: "https://postgresql.org/about/news/19"},
	}
	if !reflect.DeepEqual(items, want) {
		t.Errorf("items = %+v, want %+v", items, want)
	}
	// The model reads the issue with its links, never stripped to text.
	_, user := run.stub.messages()
	if !strings.Contains(user, "TLDR 2026-12-09") || !strings.Contains(user, "(https://go.dev/blog/go1.26)") {
		t.Errorf("user message = %q", user)
	}
}

func TestSplitRoundupReadsTheWholeOfALongIssue(t *testing.T) {
	run := newRun(t, nil) // maxContentChars defaults to 8000, which a TLDR issue exceeds
	run.stub.answer = `{"items":[]}`
	content := strings.Repeat("x", 20000) + " [last item](https://example.com/last)"
	if _, err := run.provider.SplitRoundup(context.Background(), "t", content); err != nil {
		t.Fatal(err)
	}
	if _, user := run.stub.messages(); !strings.Contains(user, "https://example.com/last") {
		t.Error("the end of a long issue was cut off")
	}
}

func TestSplitRoundupRejectsAnswersThatAreNotItems(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "Here are the items: Go 1.26"
	if _, err := run.provider.SplitRoundup(context.Background(), "t", "c"); err == nil {
		t.Error("prose was accepted as items")
	}
}

func TestRoundupSplitIsRoutedAndSeededLikeTheOtherOperations(t *testing.T) {
	if _, ok := DefaultTemplate(OpRoundupSplit); !ok {
		t.Fatal("roundup_split has no prompt template, so it cannot be seeded in Langfuse")
	}
	routes, err := ParseOperationRoutes("roundup_split=anthropic:claude-haiku")
	if err != nil {
		t.Fatal(err)
	}
	if routes[OpRoundupSplit].Primary != (Target{ProviderAnthropic, "claude-haiku"}) {
		t.Errorf("routes = %+v", routes)
	}
}

func TestSplitRoundupAsksForAnAnswerSizedForManyItems(t *testing.T) {
	cf, calls := stubProvider(t, http.StatusOK, `{"success":true,"result":{"choices":[{"message":{"content":"{\"items\":[]}"},"finish_reason":"stop"}]}}`)
	router, err := NewRouter(RouterConfig{Chat: "@cf/chat", CloudflareAccountID: "a", CloudflareAPIToken: "t",
		BaseURLs: map[string]string{ProviderCloudflare: cf.URL}})
	if err != nil {
		t.Fatal(err)
	}
	p := NewCloudflareProvider("a", "t", "@cf/chat", 0, 0, nil, WithRouter(router))
	if _, err := p.SplitRoundup(context.Background(), "t", "c"); err != nil {
		t.Fatal(err)
	}
	body := (*calls)[0].body
	if body["max_completion_tokens"].(float64) < 4096 {
		t.Errorf("max_completion_tokens = %v, too few for a 30-item issue", body["max_completion_tokens"])
	}
	if kw, _ := body["chat_template_kwargs"].(map[string]any); kw["enable_thinking"] != false {
		t.Errorf("thinking not disabled: %v", body)
	}
}
