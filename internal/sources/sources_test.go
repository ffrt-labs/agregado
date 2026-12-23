package sources

import (
	"reflect"
	"testing"
)

func TestParseAcceptsTheSourceTypesOnly(t *testing.T) {
	for _, in := range []string{"outlet", "voice", "roundup", "listings"} {
		if got, err := Parse(in); err != nil || string(got) != in {
			t.Fatalf("Parse(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "blog", "Outlet "} {
		if _, err := Parse(in); err == nil {
			t.Fatalf("Parse(%q) accepted", in)
		}
	}
}

func TestAnUntypedSourceIsJudgedAsAVoice(t *testing.T) {
	if got := (Source{ID: "1"}).Effective(); got != Voice {
		t.Fatalf("Effective = %q, want voice", got)
	}
	if got := (Source{ID: "1", Type: Outlet}).Effective(); got != Outlet {
		t.Fatalf("Effective = %q, want outlet", got)
	}
}

func TestListPutsUntypedSourcesFirstAndKeepsTypesFromTheStore(t *testing.T) {
	feeds := []Feed{{ID: "2", Title: "Deutsche Welle"}, {ID: "1", Title: "a blog"}, {ID: "3", Title: "TLDR"}}
	stored := []Typed{{ID: "2", Type: Outlet}, {ID: "3", Type: Roundup}}
	got := List(feeds, stored)
	want := []Source{
		{ID: "1", Title: "a blog"},
		{ID: "2", Title: "Deutsche Welle", Type: Outlet},
		{ID: "3", Title: "TLDR", Type: Roundup},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %+v\nwant %+v", got, want)
	}
}

// Without Miniflux (or with a feed since removed from it) a typed Source
// still shows, under the title stored with its type.
func TestListKeepsTypedSourcesMinifluxNoLongerLists(t *testing.T) {
	got := List(nil, []Typed{{ID: "9", Type: Voice, Title: "Old blog"}})
	want := []Source{{ID: "9", Title: "Old blog", Type: Voice}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %+v", got)
	}
}

func TestCountReportsSourcesByTypeWithUntypedSeparately(t *testing.T) {
	got := Count([]Source{{ID: "1"}, {ID: "2", Type: Outlet}, {ID: "3", Type: Outlet}, {ID: "4", Type: Voice}, {ID: "5", Type: Roundup}, {ID: "6", Type: Listings}})
	want := Counts{Outlet: 2, Voice: 1, Roundup: 1, Listings: 1, Untyped: 1}
	if got != want {
		t.Fatalf("Count = %+v, want %+v", got, want)
	}
}
