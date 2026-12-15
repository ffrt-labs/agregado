package seed

import (
	"net/url"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/sources"
)

const newsletters = "../ingestion/email/testdata/newsletters"

func TestLoadTakesTheNewslettersAndFeedsAsTheyArrive(t *testing.T) {
	set, err := Load(newsletters)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]Entry{}
	for _, e := range set.Entries {
		titles[e.Title] = e
	}
	// The three newsletter fixtures, titled by their subject line, each from
	// its own Source.
	for _, subject := range []string{
		"Weekly Dispatch #42 — the archived-at case",
		"The Overflow — the view-in-browser case",
		"Plain Letter — the reader-page fallback case",
	} {
		e, ok := titles[subject]
		if !ok {
			t.Errorf("no Entry titled %q; have %v", subject, keys(titles))
			continue
		}
		if e.Content == "" || e.SourceID == "" {
			t.Errorf("%q: content %q, source %q; want both", subject, e.Content, e.SourceID)
		}
	}
	// The archived-at newsletter keeps its web home's path.
	if got := titles["Weekly Dispatch #42 — the archived-at case"].URL; got != "https://dispatch.example.com/p/weekly-dispatch-42" {
		t.Errorf("archived-at URL = %q", got)
	}

	// Three Outlets report one event, so a Story can form.
	reports := map[string]bool{}
	for _, e := range set.Entries {
		if e.Title == "Bundestag passes the heating law" && set.typeOf(e.SourceID) == sources.Outlet {
			reports[e.SourceID] = true
		}
	}
	if len(reports) < 2 {
		t.Errorf("the heating law is reported by %d Outlets; want at least 2", len(reports))
	}
	var votes int
	for _, e := range set.Entries {
		if e.Vote != "" {
			votes++
		}
	}
	if votes == 0 {
		t.Error("no Entry carries a feedback vote")
	}
}

// Seeded Articles keep their fixtures' real URLs, so the PWA names each by
// its Outlet's host as it would a live one. Every Entry carries its content
// (bridge_content), so Enrichment never fetches; a Write-up's fetch goes
// through dev-safe's HTTP(S)_PROXY to a closed local port and fails on the
// machine (internal/ingestion/fetch's proxy test).
func TestLoadKeepsTheFixturesRealURLs(t *testing.T) {
	set, err := Load(newsletters)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range set.Entries {
		if seen[e.URL] {
			t.Errorf("two Entries share %s", e.URL)
		}
		seen[e.URL] = true
		u, err := url.Parse(e.URL)
		if err != nil || u.Scheme != "https" || !strings.Contains(u.Hostname(), ".") {
			t.Errorf("%q: URL %q is not a real https URL", e.Title, e.URL)
		}
		if strings.TrimSpace(e.Content) == "" {
			t.Errorf("%q has no content; Enrichment would fetch it", e.Title)
		}
	}
	if got := set.Entries[0].URL; got != "https://www.dw.com/en/bundestag-passes-heating-law/a-1001" {
		t.Errorf("first Entry's URL = %q; want the fixture's own", got)
	}
}

func keys(m map[string]Entry) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
