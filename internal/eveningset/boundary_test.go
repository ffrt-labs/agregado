package eveningset_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The core (enrichment, Stories, the Digest) must not know the Evening Set, so
// that it can be moved out or removed without editing the core (ADR-0019, #319).
//
// When this fails, turn the dependency around: let the core package own a small
// interface in its own words, implement it on the Evening Set's side and wire it
// in cmd/agregado, as digestartifact.WithExclusions does. A new storage file of
// the Evening Set's own belongs in ours.
func TestTheCoreDoesNotKnowTheEveningSet(t *testing.T) {
	core := []string{"digestartifact", "digest", "stories", "writeups", "threads", "articleindex", "preferences", "ingestion", "storage"}
	// settings_repo.go holds every section's settings.
	ours := []string{"evening_set_repo.go", "discovery_repo.go", "goal_repo.go", "settings_repo.go"}
	// The packages, the tables, and storage's helpers that read them.
	named := regexp.MustCompile(`(?i)evening[ _]?set|internal/goals|\bgoals\b|goal_?(repo|match)|bookmark_|discover(y|ies)`)
	for _, pkg := range core {
		read := 0
		err := filepath.WalkDir("../"+pkg, func(file string, entry fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") ||
				pkg == "storage" && slices.Contains(ours, entry.Name()) {
				return err
			}
			read++
			source, err := os.ReadFile(file)
			if found := named.Find(source); found != nil {
				t.Errorf("%s names %q: see this test's comment", file, found)
			}
			return err
		})
		if err != nil || read == 0 {
			t.Errorf("read %d Go files of %s, %v: was it renamed?", read, pkg, err)
		}
	}
}
