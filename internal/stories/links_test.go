package stories

import (
	"reflect"
	"testing"
)

func TestNormalizeLink(t *testing.T) {
	tests := []struct{ in, want string }{
		{"https://go.dev/blog/go1.26", "https://go.dev/blog/go1.26"},
		{"https://go.dev/blog/go1.26/", "https://go.dev/blog/go1.26"},
		{"https://go.dev/blog/go1.26?utm_source=tldr&utm_medium=email", "https://go.dev/blog/go1.26"},
		{"https://example.com/a?id=3&utm_campaign=x&fbclid=1", "https://example.com/a?id=3"},
		{"https://example.com/a#comments", "https://example.com/a"},
		{"HTTPS://Example.COM/A", "https://example.com/A"},
		{"https://example.com/", "https://example.com"},
		{" https://example.com/a ", "https://example.com/a"},
		{"mailto:a@example.com", ""},
		{"not a url", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := NormalizeLink(tt.in); got != tt.want {
			t.Errorf("NormalizeLink(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestLinkVariantsMatchACanonicalURLWithOrWithoutItsTrailingSlash(t *testing.T) {
	got := LinkVariants("https://www.postgresql.org/about/news/19")
	want := []string{"https://www.postgresql.org/about/news/19", "https://www.postgresql.org/about/news/19/",
		"http://www.postgresql.org/about/news/19", "http://www.postgresql.org/about/news/19/"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if LinkVariants("") != nil {
		t.Error("an empty link has variants")
	}
}

func TestSameLink(t *testing.T) {
	if !SameLink("https://dw.com/a/?utm_source=x", "http://dw.com/a") {
		t.Error("a tracked link and the canonical URL differ")
	}
	if SameLink("https://dw.com/a", "https://dw.com/b") || SameLink("", "") {
		t.Error("different or empty links match")
	}
}
