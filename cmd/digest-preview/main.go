// Command digest-preview renders the Digest email from fixture data, with no
// database or model call, so the template can be checked in a browser:
//
//	go run ./cmd/digest-preview > preview.html
//	go run ./cmd/digest-preview -empty > preview.html
//	go run ./cmd/digest-preview -text
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
)

const baseURL = "https://agregado.example"

func main() {
	empty := flag.Bool("empty", false, "render the empty Digest")
	text := flag.Bool("text", false, "print the plain-text part instead of the HTML")
	flag.Parse()

	html, plain := digestartifact.Render(fixture(*empty))
	if *text {
		fmt.Fprint(os.Stdout, plain)
		return
	}
	fmt.Fprint(os.Stdout, html)
}

func fixture(empty bool) digestartifact.Artifact {
	a := digestartifact.Artifact{Date: time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC), CandidateCount: 37}
	if empty {
		a.EmptyReason = "No Articles finished Enrichment between Nov 13 08:00 and Nov 14 08:00."
		return a
	}
	items := []digestartifact.Candidate{
		// A Headline that also clears the Score floor: three Sources reported
		// one event; its headline Article lends the title and Summary.
		{Article: digestartifact.Article{ID: "story-1", Kind: digestartifact.KindStory, Score: 4, Coverage: 3,
			Sources: []string{"The New York Times", "Deutsche Welle", "TLDR"},
			Title:   "German parliament passes the heating law after months of coalition fights",
			Summary: `{"kind":"news","claims":["The Bundestag passed the building energy law on Friday.","Heat pumps become the default for new installations from 2027."],"entities":["Bundestag"]}`,
			Topics:  []string{"politics"}}},
		// A Headline by Coverage alone: widely reported, scored low.
		{Article: digestartifact.Article{ID: "story-2", Kind: digestartifact.KindStory, Score: 1, Coverage: 6,
			Sources: []string{"Reuters", "BBC News", "Deutsche Welle", "Le Monde", "The Guardian", "NPR"},
			Title:   "Earthquake of magnitude 7.1 strikes off the coast of Chile",
			Summary: `{"kind":"news","claims":["The quake struck 40 km offshore at a depth of 30 km."],"entities":["Chile"]}`,
			Topics:  []string{"world"}}},
		// A For you Story: two Sources, below the Headlines minimum.
		{Article: digestartifact.Article{ID: "story-3", Kind: digestartifact.KindStory, Score: 4, Coverage: 2,
			Sources: []string{"Ars Technica", "The Verge"},
			Title:   "EU opens an inquiry into app store fees",
			Summary: `{"kind":"news","claims":["The Commission will examine fees charged to developers."],"entities":["European Commission"]}`,
			Topics:  []string{"tech"}}},
		// Score 5, several topics, structured Summary.
		{Article: digestartifact.Article{ID: "1", Score: 5, CanonicalURL: "https://www.example.com/2026/11/frontier-models",
			Title:   "Frontier labs quietly shift from scale to post-training",
			Summary: `{"kind":"analysis","claims":["Three of the four largest labs now spend more on post-training than on pre-training runs.","The shift shows up first in release notes, not in benchmarks."],"entities":["OpenAI","Anthropic"]}`,
			Topics:  []string{"AI", "industry", "research"}}},
		// Score 4, one topic, partial content marker.
		{Article: digestartifact.Article{ID: "2", Score: 4, CanonicalURL: "https://news.example.org/postgres-18",
			Title:   "Postgres 18 ships asynchronous I/O & <virtual> generated columns",
			Summary: "[content: partial]\n" + `{"kind":"news","claims":["Async I/O lands behind a setting that defaults to worker mode.","Virtual generated columns become the default."],"entities":["PostgreSQL"]}`,
			Topics:  []string{"data"}}},
		// Score 3, no topics, lead extract (no kind).
		{Article: digestartifact.Article{ID: "3", Score: 3, CanonicalURL: "https://blog.example.net/notes/week-46",
			Title:   "Weeknotes: rebuilding the garden shed",
			Summary: "Weeknotes: rebuilding the garden shed\nThe old roof finally gave in. This week was mostly about choosing between felt and metal sheets. Metal won."}},
		// Exploration pick below the floor; the URL can't be parsed, so the author shows.
		{Exploration: true, Article: digestartifact.Article{ID: "4", Score: 2, CanonicalURL: "::not a url", Author: "Jane Doe",
			Title:   "Why medieval bridges outlast modern ones",
			Summary: `{"kind":"opinion","claims":["Masonry arches carry load in compression, which stone handles for centuries."],"entities":[]}`,
			Topics:  []string{"history", "engineering"}}},
	}
	// story-3 has no Write-up (it failed or the budget ran out), so it keeps
	// its headline Article's claims.
	ledes := map[string]string{
		"story-1": "The Bundestag passed the building energy law on Friday, ending months of coalition fights over heat pumps.",
		"story-2": "A magnitude 7.1 earthquake struck off the coast of central Chile early on Sunday, prompting a brief tsunami warning.",
	}
	for _, c := range items {
		item := digestartifact.Item{Candidate: c,
			ReadURL: baseURL + "/articles/" + c.ID, UpvoteURL: baseURL + "/f/" + c.ID + "/up", DownvoteURL: baseURL + "/f/" + c.ID + "/down"}
		item.Section = digestartifact.SectionForYou
		if c.IsStory() {
			// The Edition's Story page; a Story with a Write-up shows its
			// lede in place of the headline's claims (#256).
			page := baseURL + digestartifact.EditionStoryPath(a.Date, c.ID)
			item.Lede = ledes[c.ID]
			item.ReadURL, item.UpvoteURL, item.DownvoteURL = page, page+"/vote/up", page+"/vote/down"
			if c.ID == "story-1" {
				// A continuation in a Thread links to the Story it updates (#257).
				item.UpdateURL = baseURL + digestartifact.EditionStoryPath(a.Date.AddDate(0, 0, -1), "story-0")
			}
			if c.Coverage >= digestartifact.DefaultHeadlineRules.MinCoverage {
				item.Section, item.MatchesInterests = digestartifact.SectionHeadlines, c.Score >= 3
			}
		}
		a.Items = append(a.Items, item)
	}
	a.SelectedCount = len(a.Items)
	return a
}
