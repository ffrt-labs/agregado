//go:build integration

package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/preferences"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// Every accepted PREFERENCES.md is kept; the newest is in force, and saving
// the text in force again adds no version.
func TestTheNewestPreferenceProfileIsInForce(t *testing.T) {
	ctx := context.Background()
	repo := NewPreferenceProfileRepo(migratedDB(t))
	if _, err := repo.Current(ctx); !errors.Is(err, preferences.ErrNoProfile) {
		t.Fatalf("current before any save = %v, want ErrNoProfile", err)
	}
	for _, s := range []struct {
		text, source string
		added        bool
	}{
		{"# v1", "manual", true},
		{"# v2", "regenerated", true},
		{"# v2", "manual", false},
		{"# v1", "manual", true},
	} {
		added, err := repo.Save(ctx, s.text, s.source)
		if err != nil || added != s.added {
			t.Fatalf("save %q = %v, %v; want added %v", s.text, added, err, s.added)
		}
	}
	if current, err := repo.Current(ctx); err != nil || current != "# v1" {
		t.Errorf("current = %q, %v", current, err)
	}
	versions, err := repo.Versions(ctx, 2)
	if err != nil || len(versions) != 2 || versions[0].Content != "# v1" || versions[1].Content != "# v2" ||
		versions[1].Source != "regenerated" || versions[0].CreatedAt.IsZero() {
		t.Fatalf("versions = %+v, %v", versions, err)
	}
	v, err := repo.Version(ctx, versions[1].ID)
	if err != nil || v != versions[1] {
		t.Errorf("version %d = %+v, %v", versions[1].ID, v, err)
	}
	if _, err := repo.Version(ctx, 999); !errors.Is(err, preferences.ErrNoVersion) {
		t.Errorf("missing version = %v, want ErrNoVersion", err)
	}
	if _, err := repo.Save(ctx, "# v3", "pasted"); err == nil {
		t.Error("a version from an unknown source was stored")
	}
}

// Unset settings read their defaults; stored ones read back.
func TestReaderSettingsReadTheirDefaultsUntilSet(t *testing.T) {
	ctx := context.Background()
	repo := NewSettingsRepo(migratedDB(t))
	if n, err := repo.MinCoverage(ctx); err != nil || n != stories.DefaultMinCoverage {
		t.Errorf("default min coverage = %d, %v", n, err)
	}
	if rules, err := repo.HeadlineRules(ctx); err != nil || rules != (digestartifact.HeadlineRules{}).OrDefaults() {
		t.Errorf("default headline rules = %+v, %v", rules, err)
	}
	if day, err := repo.WeekendDay(ctx); err != nil || day != time.Friday {
		t.Errorf("default weekend day = %s, %v", day, err)
	}
	if sections, err := repo.WriteUpSections(ctx); err != nil || !equal(sections, writeups.DefaultSections) {
		t.Errorf("default sections = %v, %v", sections, err)
	}

	if err := repo.SetMinCoverage(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetMinCoverage(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.MinCoverage(ctx); err != nil || n != 5 {
		t.Errorf("min coverage = %d, %v", n, err)
	}
	rules := digestartifact.HeadlineRules{MinCoverage: 3, Size: 7, PerTag: 2}
	if err := repo.SetHeadlineRules(ctx, rules); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.HeadlineRules(ctx); err != nil || got != rules {
		t.Errorf("headline rules = %+v, %v", got, err)
	}
	// Sunday is 0: stored, it is not taken for unset.
	for _, day := range []time.Weekday{time.Thursday, time.Sunday} {
		if err := repo.SetWeekendDay(ctx, day); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.WeekendDay(ctx); err != nil || got != day {
			t.Errorf("weekend day = %s, %v, want %s", got, err, day)
		}
	}
	want := writeups.DefaultSections[:1]
	if err := repo.SetWriteUpSections(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.WriteUpSections(ctx); err != nil || !equal(got, want) {
		t.Errorf("sections = %v, %v", got, err)
	}
}

// A Source's type is replaced on a second save; an empty title keeps the
// stored one.
func TestASourceTypeIsReplacedAndKeepsItsTitle(t *testing.T) {
	ctx := context.Background()
	repo := NewSourceTypeRepo(migratedDB(t))
	for _, typed := range []sources.Typed{
		{ID: "2", Type: sources.Voice, Title: "Blog"},
		{ID: "1", Type: sources.Outlet, Title: "Wire"},
		{ID: "1", Type: sources.Roundup},
	} {
		if err := repo.SetType(ctx, typed); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.Types(ctx)
	if err != nil || len(got) != 2 || got[0] != (sources.Typed{ID: "1", Type: sources.Roundup, Title: "Wire"}) ||
		got[1] != (sources.Typed{ID: "2", Type: sources.Voice, Title: "Blog"}) {
		t.Errorf("types = %+v, %v", got, err)
	}
}
