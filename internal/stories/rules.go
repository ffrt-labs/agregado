// Package stories groups Outlets' and Roundups' Articles that report one
// event into Stories (CONTEXT.md, ADR-0014). Articles are embedded, their
// nearest recent neighbours become candidates, and a cheap model call
// confirms each Article against the whole Story. The rules a Story is judged by (Coverage, tag, Score,
// headline) are pure functions over its member Articles; nothing derived is
// stored.
package stories

import (
	"sort"
	"time"

	"github.com/felipeafreitas/agregado/internal/sources"
)

// DefaultMinCoverage is how many distinct Outlets or Roundups a Story needs
// unless Settings say otherwise. Below 2 it would not be a Story at all.
const DefaultMinCoverage = 2

// Member is one Article in a Story, with its Source.
type Member struct {
	ArticleID, SourceID, SourceTitle string
	// SourceType is the Source's type now; untyped is a Voice.
	SourceType                           sources.Type
	Title, CanonicalURL, Author, Summary string
	Tags                                 []string
	Score                                int
	// Skipped is the Article's Skipped flag (#255).
	Skipped     bool
	PublishedAt *time.Time
	// LinksTo is the URL a Roundup item links to, "" for none.
	LinksTo string
	// EntryID is the Article's Miniflux entry id, 0 for none: a Write-up
	// reads an email-only Article's content from Miniflux (#256).
	EntryID int64
}

// Echoes splits members into those that report and the Roundup items that
// only link to another member's report (#254). An echo still counts in
// Coverage; a Story page shows the reporting once and names the echo's
// Roundup as also covering it.
func Echoes(members []Member) (reporting, echoes []Member) {
	for _, m := range members {
		if m.LinksTo != "" && m.SourceType == sources.Roundup && linksToAnother(m, members) {
			echoes = append(echoes, m)
			continue
		}
		reporting = append(reporting, m)
	}
	return reporting, echoes
}

func linksToAnother(item Member, members []Member) bool {
	for _, m := range members {
		if m.ArticleID != item.ArticleID && SameLink(item.LinksTo, m.CanonicalURL) {
			return true
		}
	}
	return false
}

// Joins reports whether a Source of type t takes part in Stories. A Voice's
// Article, or an untyped Source's, is judged alone.
func Joins(t sources.Type) bool { return t == sources.Outlet || t == sources.Roundup }

// Coverage is how many distinct Sources reported the Story: two Articles of
// one Source count once. Only Outlets and Roundups count, so a Source retyped
// as a Voice after its Article joined no longer adds reach.
func Coverage(members []Member) int {
	seen := map[string]bool{}
	for _, m := range members {
		if Joins(m.SourceType) && m.SourceID != "" {
			seen[m.SourceID] = true
		}
	}
	return len(seen)
}

// IsStory reports whether members are a Story: Coverage of at least
// minCoverage, and never less than DefaultMinCoverage.
func IsStory(members []Member, minCoverage int) bool {
	if minCoverage < DefaultMinCoverage {
		minCoverage = DefaultMinCoverage
	}
	return Coverage(members) >= minCoverage
}

// ranked orders members as the headline is picked: highest Score, then an
// Outlet before a Roundup (it reports rather than links), then the earliest
// published, then by id for a stable order.
func ranked(members []Member) []Member {
	out := append([]Member(nil), members...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if (a.SourceType == sources.Outlet) != (b.SourceType == sources.Outlet) {
			return a.SourceType == sources.Outlet
		}
		if a.PublishedAt != nil && b.PublishedAt != nil && !a.PublishedAt.Equal(*b.PublishedAt) {
			return a.PublishedAt.Before(*b.PublishedAt)
		}
		if (a.PublishedAt == nil) != (b.PublishedAt == nil) {
			return a.PublishedAt != nil
		}
		return a.ArticleID < b.ArticleID
	})
	return out
}

// Headline is the Article that names the Story until Write-ups exist: the
// first by Score, then Outlet, then publication. A Roundup item that only
// links to another member's report never names it: the report does.
func Headline(members []Member) Member {
	if len(members) == 0 {
		return Member{}
	}
	if reporting, _ := Echoes(members); len(reporting) > 0 {
		members = reporting
	}
	return ranked(members)[0]
}

// Tag is the tag most common among the Story's Articles; a tie goes to the
// tag found first in headline order.
func Tag(members []Member) string {
	counts := map[string]int{}
	var order []string
	for _, m := range ranked(members) {
		for _, tag := range m.Tags {
			if tag == "" {
				continue
			}
			if counts[tag] == 0 {
				order = append(order, tag)
			}
			counts[tag]++
		}
	}
	best := ""
	for _, tag := range order {
		if counts[tag] > counts[best] {
			best = tag
		}
	}
	return best
}

// Score is the highest Score among the Story's Articles.
func Score(members []Member) int {
	best := 0
	for _, m := range members {
		if m.Score > best {
			best = m.Score
		}
	}
	return best
}

// Skipped reports whether most of the Story's Articles are Skipped (#255):
// more than half, so an even split is not Skipped. A Skipped Story never
// reaches Headlines.
func Skipped(members []Member) bool {
	n := 0
	for _, m := range members {
		if m.Skipped {
			n++
		}
	}
	return n*2 > len(members)
}

// SourceGroup is one Source's Articles in a Story.
type SourceGroup struct {
	SourceID, Title string
	Type            sources.Type
	Articles        []Member
}

// BySource groups members under their Source, Sources in headline order.
func BySource(members []Member) []SourceGroup {
	var groups []SourceGroup
	index := map[string]int{}
	for _, m := range ranked(members) {
		i, ok := index[m.SourceID]
		if !ok {
			i = len(groups)
			index[m.SourceID] = i
			groups = append(groups, SourceGroup{SourceID: m.SourceID, Title: m.SourceTitle, Type: m.SourceType})
		}
		groups[i].Articles = append(groups[i].Articles, m)
	}
	return groups
}

// SourceTitles are the Story's Sources by name, in headline order.
func SourceTitles(members []Member) []string {
	var out []string
	for _, g := range BySource(members) {
		title := g.Title
		if title == "" {
			title = "Source " + g.SourceID
		}
		out = append(out, title)
	}
	return out
}
