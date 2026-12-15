package writeups

import (
	"errors"
	"fmt"
	"strings"
)

// The sections of a Story page. Which are shown, and in what order, is a
// reader setting; a section with nothing in it is never shown.
const (
	SectionSummary      = "summary"
	SectionHighlights   = "highlights"
	SectionQuote        = "quote"
	SectionPerspectives = "perspectives"
	SectionTimeline     = "timeline"
	SectionImages       = "images"
	SectionSources      = "sources"
)

// DefaultSections shows every section, in this order, until Settings say
// otherwise.
var DefaultSections = []string{SectionSummary, SectionHighlights, SectionQuote, SectionPerspectives, SectionTimeline, SectionImages, SectionSources}

// SectionTitles name the sections for the reader.
var SectionTitles = map[string]string{
	SectionSummary:      "Summary",
	SectionHighlights:   "Highlights",
	SectionQuote:        "Quote",
	SectionPerspectives: "Perspectives",
	SectionTimeline:     "Timeline",
	SectionImages:       "Images",
	SectionSources:      "Sources",
}

// ParseSections checks the sections to show, in order: known names, each
// once, at least one.
func ParseSections(names []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, n := range names {
		n = strings.TrimSpace(n)
		if _, ok := SectionTitles[n]; !ok {
			return nil, fmt.Errorf("unknown Write-up section %q", n)
		}
		if seen[n] {
			return nil, fmt.Errorf("the Write-up section %q is given twice", n)
		}
		seen[n] = true
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, errors.New("show at least one Write-up section")
	}
	return out, nil
}
