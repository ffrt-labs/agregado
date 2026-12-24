package pwa

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/preferences"
	"github.com/felipeafreitas/agregado/internal/sources"
)

const profile = `# PREFERENCES

Agregado scores every Article against this profile.

## Topics I want

- Go and Postgres internals

## Topics I skip

- crypto

## Sources I trust

- LWN

## Kinds of articles I skip

- listicles
`

// row finds the Sources table row of one Source.
func row(t *testing.T, body, id string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<tr id="source-` + id + `">.*?</tr>`).FindString(body)
	if m == "" {
		t.Fatalf("no row for Source %s:\n%s", id, body)
	}
	return m
}

func TestSettingsShowEverySourceWithItsTypeAndUntypedAsVoice(t *testing.T) {
	f := newFixture()
	f.feeds = fakeFeeds{{ID: "1", Title: "Deutsche Welle"}, {ID: "2", Title: "A blog"}, {ID: "3", Title: "TLDR"}}
	f.types.typed = []sources.Typed{{ID: "1", Type: sources.Outlet}, {ID: "3", Type: sources.Roundup}}
	w := f.serve(get("/settings"))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if r := row(t, body, "1"); !strings.Contains(r, "Deutsche Welle") || !strings.Contains(r, `value="outlet" selected`) {
		t.Fatalf("Outlet row: %s", r)
	}
	if r := row(t, body, "2"); !strings.Contains(r, "untyped, judged as a Voice") {
		t.Fatalf("untyped row: %s", r)
	}
	if r := row(t, body, "3"); !strings.Contains(r, `value="roundup" selected`) {
		t.Fatalf("Roundup row: %s", r)
	}
	if strings.Index(body, `id="source-2"`) > strings.Index(body, `id="source-1"`) {
		t.Fatal("untyped Sources are not listed first")
	}
	// Phase 4 needs the count of Sources by type.
	for _, want := range []string{"1 Outlet", "0 Voices", "1 Roundup", "0 Listings", "1 untyped"} {
		if !strings.Contains(body, want) {
			t.Fatalf("Settings miss the count %q", want)
		}
	}
}

func TestSettingATypePersistsIt(t *testing.T) {
	f := newFixture()
	f.feeds = fakeFeeds{{ID: "2", Title: "A blog"}}
	w := f.serve(post("/settings/sources", url.Values{"type_2": {"voice"}}))
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/settings") {
		t.Fatalf("status %d, Location %q", w.Code, w.Header().Get("Location"))
	}
	if len(f.types.typed) != 1 || f.types.typed[0] != (sources.Typed{ID: "2", Type: sources.Voice, Title: "A blog"}) {
		t.Fatalf("stored %+v", f.types.typed)
	}
	if r := row(t, f.serve(get("/settings")).Body.String(), "2"); !strings.Contains(r, `value="voice" selected`) {
		t.Fatalf("row after typing: %s", r)
	}
}

func TestAnUnknownTypeIsRefused(t *testing.T) {
	f := newFixture()
	f.feeds = fakeFeeds{{ID: "2", Title: "A blog"}}
	if w := f.serve(post("/settings/sources", url.Values{"type_2": {"blog"}})); w.Code != http.StatusBadRequest {
		t.Fatalf("status %d", w.Code)
	}
	if len(f.types.typed) != 0 {
		t.Fatal("stored an unknown type")
	}
}

// One Save writes every changed row; rows left alone are not written.
func TestSavingSourcesWritesEveryChangedRowAtOnce(t *testing.T) {
	f := newFixture()
	f.feeds = fakeFeeds{{ID: "1", Title: "Deutsche Welle"}, {ID: "2", Title: "A blog"}, {ID: "3", Title: "TLDR"}}
	f.types.typed = []sources.Typed{{ID: "1", Type: sources.Outlet, Title: "Deutsche Welle"}}
	w := f.serve(post("/settings/sources", url.Values{"type_1": {"outlet"}, "type_2": {"voice"}, "type_3": {"roundup"}, "bulk_type": {""}}))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/settings?tab=sources&done=type" {
		t.Fatalf("status %d, Location %q", w.Code, w.Header().Get("Location"))
	}
	got := map[string]sources.Type{}
	for _, typed := range f.types.typed {
		got[typed.ID] = typed.Type
	}
	if len(got) != 3 || got["2"] != sources.Voice || got["3"] != sources.Roundup {
		t.Fatalf("stored %+v", f.types.typed)
	}
}

// Apply gives every checked Source the one chosen type, whatever its row says.
func TestApplyingATypeToCheckedSources(t *testing.T) {
	f := newFixture()
	f.feeds = fakeFeeds{{ID: "1", Title: "A"}, {ID: "2", Title: "B"}, {ID: "3", Title: "C"}}
	w := f.serve(post("/settings/sources", url.Values{"apply": {"1"}, "bulk_type": {"outlet"}, "pick": {"1", "3"}, "type_2": {"roundup"}}))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status %d", w.Code)
	}
	if len(f.types.typed) != 2 || f.types.typed[0].Type != sources.Outlet || f.types.typed[1] != (sources.Typed{ID: "3", Type: sources.Outlet, Title: "C"}) {
		t.Fatalf("stored %+v", f.types.typed)
	}
	if w := f.serve(post("/settings/sources", url.Values{"apply": {"1"}, "bulk_type": {""}, "pick": {"2"}})); w.Code != http.StatusBadRequest {
		t.Fatalf("apply without a type: status %d", w.Code)
	}
}

// The page opens one tab at a time; the others are in the page, hidden.
func TestSettingsOpenOneTab(t *testing.T) {
	f := newFixture()
	body := f.serve(get("/settings")).Body.String()
	if !strings.Contains(body, `id="tab-sources" data-tab="sources">`) || !strings.Contains(body, `id="tab-headlines" data-tab="headlines" hidden>`) {
		t.Fatalf("default tab is not Sources:\n%s", body)
	}
	body = f.serve(get("/settings?tab=headlines")).Body.String()
	if !strings.Contains(body, `id="tab-headlines" data-tab="headlines">`) || !strings.Contains(body, `id="tab-sources" data-tab="sources" hidden>`) {
		t.Fatal("?tab=headlines does not open Headlines")
	}
	if !strings.Contains(body, `href="/settings?tab=headlines" data-tab="headlines" aria-current="true"`) {
		t.Fatal("the open tab is not marked")
	}
}

// Without Miniflux configured, typed Sources still show and can be retyped.
func TestWithoutMinifluxSettingsListTheTypedSources(t *testing.T) {
	f := newFixture()
	f.types.typed = []sources.Typed{{ID: "9", Type: sources.Voice, Title: "Old blog"}}
	body := f.serve(get("/settings")).Body.String()
	if r := row(t, body, "9"); !strings.Contains(r, "Old blog") {
		t.Fatalf("row: %s", r)
	}
	if !strings.Contains(body, "Miniflux is not configured") {
		t.Fatal("Settings don't say why untyped Sources are missing")
	}
}

func TestSavingPreferencesCreatesAManualVersion(t *testing.T) {
	f := newFixture()
	w := f.serve(post("/settings/preferences", url.Values{"profile": {profile}}))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if len(f.profiles.versions) != 1 || f.profiles.versions[0].Source != preferences.SourceManual || f.profiles.versions[0].Content != profile {
		t.Fatalf("versions = %+v", f.profiles.versions)
	}
	body := f.serve(get("/settings")).Body.String()
	if !strings.Contains(body, "- Go and Postgres internals") || !strings.Contains(body, "manual") {
		t.Fatalf("Settings don't show the saved profile and its version:\n%s", body)
	}
}

// A profile that fails validation is shown again with the reason, so an edit
// typed on a phone is not lost.
func TestAnInvalidProfileIsShownAgainWithTheReason(t *testing.T) {
	f := newFixture()
	text := "# PREFERENCES\n\n## Topics I want\n\n- my unsaved edit\n"
	w := f.serve(post("/settings/preferences", url.Values{"profile": {text}}))
	body := w.Body.String()
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d", w.Code)
	}
	if !strings.Contains(body, "missing section") || !strings.Contains(body, "- my unsaved edit") {
		t.Fatalf("the error or the edit is missing:\n%s", body)
	}
	if len(f.profiles.versions) != 0 {
		t.Fatal("an invalid profile was stored")
	}
}

func TestRestoringAnOlderVersionMakesItCurrent(t *testing.T) {
	f := newFixture()
	newer := strings.Replace(profile, "- crypto", "- crypto\n- celebrity news", 1)
	f.profiles.versions = []preferences.Version{
		{ID: 1, Content: profile, Source: preferences.SourceManual},
		{ID: 2, Content: newer, Source: preferences.SourceRegenerated},
	}
	body := f.serve(get("/settings")).Body.String()
	if !strings.Contains(body, `action="/settings/preferences/versions/1/restore"`) {
		t.Fatalf("no restore button for version 1:\n%s", body)
	}
	w := f.serve(post("/settings/preferences/versions/1/restore", nil))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status %d", w.Code)
	}
	if current := f.profiles.versions[len(f.profiles.versions)-1].Content; current != profile {
		t.Fatalf("current = %q", current)
	}
	if w := f.serve(post("/settings/preferences/versions/99/restore", nil)); w.Code != http.StatusNotFound {
		t.Fatalf("unknown version: status %d", w.Code)
	}
}
