package writeups

import (
	"reflect"
	"testing"
)

func TestParseSectionsKeepsTheReadersOrder(t *testing.T) {
	got, err := ParseSections([]string{"timeline", " summary ", "sources"})
	if err != nil || !reflect.DeepEqual(got, []string{SectionTimeline, SectionSummary, SectionSources}) {
		t.Fatalf("sections = %v, %v", got, err)
	}
}

func TestParseSectionsRejectsUnknownRepeatedOrNone(t *testing.T) {
	for _, names := range [][]string{{"summary", "why_it_matters"}, {"summary", "summary"}, {}} {
		if _, err := ParseSections(names); err == nil {
			t.Errorf("ParseSections(%v) accepted", names)
		}
	}
}

func TestEverySectionIsShownByDefault(t *testing.T) {
	want := []string{SectionSummary, SectionHighlights, SectionQuote, SectionPerspectives, SectionTimeline, SectionImages, SectionSources}
	if !reflect.DeepEqual(DefaultSections, want) {
		t.Fatalf("default = %v", DefaultSections)
	}
}
