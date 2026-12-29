package bridgeadmin

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestExtractLinks_TakesWebHrefsFromTheHTMLInOrderOnce(t *testing.T) {
	html := `<html><body>
		<p>Hi! <a href="https://tldr.tech/confirm?t=abc&amp;u=1">  Confirm   your
		subscription </a></p>
		<a href="mailto:dan@tldr.tech">mail us</a>
		<a href="javascript:alert(1)">evil</a>
		<a href="https://tldr.tech/confirm?t=abc&amp;u=1">again</a>
		<a href="http://tldr.tech/unsubscribe"><img src="cid:x"></a>
		<a>no href</a>
	</body></html>`
	got := ExtractLinks(html, "https://ignored.example/when-html-exists")
	want := []Link{
		{URL: "https://tldr.tech/confirm?t=abc&u=1", Text: "Confirm your subscription"},
		{URL: "http://tldr.tech/unsubscribe", Text: ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links = %+v\nwant %+v", got, want)
	}
}

func TestExtractLinks_FallsBackToURLsInTheTextPart(t *testing.T) {
	text := "Confirm here: https://example.com/c?x=1.\nOr (https://example.com/other) - thanks"
	got := ExtractLinks("", text)
	want := []Link{{URL: "https://example.com/c?x=1"}, {URL: "https://example.com/other"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links = %+v\nwant %+v", got, want)
	}
}

func TestExtractLinks_NoBodyNoLinks(t *testing.T) {
	if got := ExtractLinks("", ""); len(got) != 0 {
		t.Errorf("links = %+v", got)
	}
}

func TestExtractLinks_StopsAtSixtyLinks(t *testing.T) {
	var html, text strings.Builder
	for i := range 70 {
		fmt.Fprintf(&html, `<a href="https://example.com/%d">link</a>`, i)
		fmt.Fprintf(&text, "https://example.com/%d\n", i)
	}
	for name, got := range map[string][]Link{
		"html": ExtractLinks(html.String(), ""),
		"text": ExtractLinks("", text.String()),
	} {
		if len(got) != 60 {
			t.Errorf("%s: got %d links, want 60", name, len(got))
			continue
		}
		if got[0].URL != "https://example.com/0" || got[59].URL != "https://example.com/59" {
			t.Errorf("%s: kept %s to %s, want the first 60", name, got[0].URL, got[59].URL)
		}
	}
}
