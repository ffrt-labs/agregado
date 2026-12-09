package digestartifact

import "sort"

// HeadlineRules pick the Digest's Headlines (CONTEXT.md: Digest, #255): the
// Stories your Sources covered most widely, chosen by Coverage, not taste.
// They are Settings; a zero field takes its default.
type HeadlineRules struct {
	// MinCoverage is the Coverage a Story needs to be a Headline.
	MinCoverage int
	// Size is the most Headlines a Digest has. There is no padding.
	Size int
	// PerTag is the most Headlines one tag may fill.
	PerTag int
}

// DefaultHeadlineRules apply until Settings say otherwise.
var DefaultHeadlineRules = HeadlineRules{MinCoverage: 3, Size: 5, PerTag: 2}

// OrDefaults fills each zero field with its default.
func (r HeadlineRules) OrDefaults() HeadlineRules {
	if r.MinCoverage <= 0 {
		r.MinCoverage = DefaultHeadlineRules.MinCoverage
	}
	if r.Size <= 0 {
		r.Size = DefaultHeadlineRules.Size
	}
	if r.PerTag <= 0 {
		r.PerTag = DefaultHeadlineRules.PerTag
	}
	return r
}

// Headlines picks from candidates the Stories with at least MinCoverage that
// are not Skipped, highest Coverage first (then Score, then id), at most
// PerTag per tag and Size in all. A Story's tag is its first topic. Taste
// plays no part beyond Skipped: a Story you would score 1 still qualifies.
func Headlines(candidates []Article, rules HeadlineRules) []Article {
	rules = rules.OrDefaults()
	var eligible []Article
	for _, a := range candidates {
		if a.IsStory() && !a.Skipped && a.Coverage >= rules.MinCoverage {
			eligible = append(eligible, a)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		a, b := eligible[i], eligible[j]
		if a.Coverage != b.Coverage {
			return a.Coverage > b.Coverage
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return a.ID < b.ID
	})
	var out []Article
	perTag := map[string]int{}
	for _, a := range eligible {
		if len(out) == rules.Size {
			break
		}
		tag := firstTopic(a.Topics)
		if perTag[tag] == rules.PerTag {
			continue
		}
		perTag[tag]++
		out = append(out, a)
	}
	return out
}
