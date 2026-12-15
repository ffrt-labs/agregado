package seed

import (
	"net/url"
	"regexp"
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
	if got := titles["Weekly Dispatch #42 — the archived-at case"].URL; got != LinkOrigin+"/dispatch.example.com/p/weekly-dispatch-42" {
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

// Every URL the server could fetch (an Entry's canonical URL, a link in its
// content) is on a closed loopback port, so neither Enrichment nor a Write-up
// leaves the machine, not even for a DNS lookup.
func TestLoadKeepsEveryURLOnTheMachine(t *testing.T) {
	set, err := Load(newsletters)
	if err != nil {
		t.Fatal(err)
	}
	link := regexp.MustCompile(`https?://[^\s)\]"'<>]+`)
	seen := map[string]bool{}
	for _, e := range set.Entries {
		if seen[e.URL] {
			t.Errorf("two Entries share %s", e.URL)
		}
		seen[e.URL] = true
		for _, raw := range append([]string{e.URL}, link.FindAllString(e.Content, -1)...) {
			u, err := url.Parse(raw)
			if err != nil || u.Host != "127.0.0.1:9" {
				t.Errorf("%q: URL %q is not on %s", e.Title, raw, LinkOrigin)
			}
		}
	}
}

func keys(m map[string]Entry) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
