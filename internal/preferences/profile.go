// Package preferences owns PREFERENCES.md: the preference profile a Score is
// judged against. Every accepted version lives in Agregado's own database,
// the only copy; it is edited in the PWA's Settings (ADR-0015), so no file or
// bind mount is involved.
package preferences

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MaxBytes bounds the profile. It travels in every preference_score prompt,
// so its size is paid once per enriched Article.
const MaxBytes = 8 * 1024

// Sections are the H2 headings a profile must contain, each exactly once and
// holding only bullet points. The shape dates from the Google Docs Markdown
// round-trip (ADR-0010) and stays so every stored version keeps validating;
// anything richer is rejected.
var Sections = []string{"Topics I want", "Topics I skip", "Sources I trust", "Kinds of articles I skip"}

const title = "# PREFERENCES"

// examplePrefix marks the seeded placeholder bullets. They are kept in the
// document as guidance but never reach a model.
const examplePrefix = "(example:"

// Normalize canonicalizes line endings and drops trailing spaces (Google
// Docs appended them to list items; a phone keyboard can too), so an
// unchanged profile normalizes identically on every save.
func Normalize(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n")) + "\n"
}

// Validate normalizes text and checks it has the shape described by Sections.
// The returned text is what gets stored.
func Validate(text string) (string, error) {
	text = Normalize(text)
	if len(text) > MaxBytes {
		return "", fmt.Errorf("profile is %d bytes; the limit is %d", len(text), MaxBytes)
	}

	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if !strings.EqualFold(lines[0], title) {
		return "", fmt.Errorf("profile must start with %q", title)
	}

	seen := map[string]bool{}
	section := ""
	for i, line := range lines[1:] {
		n := i + 2
		switch {
		case strings.HasPrefix(line, "## "):
			name := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			if !isSection(name) {
				return "", fmt.Errorf("line %d: unknown section %q; sections are %s", n, name, strings.Join(Sections, ", "))
			}
			if seen[name] {
				return "", fmt.Errorf("line %d: section %q appears twice", n, name)
			}
			seen[name], section = true, name
		case strings.HasPrefix(line, "#"):
			return "", fmt.Errorf("line %d: only the title and the %d section headings are allowed", n, len(Sections))
		case strings.HasPrefix(line, "|"):
			return "", fmt.Errorf("line %d: tables are not allowed", n)
		case line == "" || section == "":
			// Blank lines anywhere; free prose only between the title and the
			// first section.
		case !isBullet(line):
			return "", fmt.Errorf("line %d: section %q may only contain bullet points", n, section)
		}
	}
	for _, name := range Sections {
		if !seen[name] {
			return "", fmt.Errorf("missing section %q", name)
		}
	}
	return text, nil
}

// Limits on what a regeneration may write. Without them each nightly rewrite
// appends to the last one's bullets and the profile only grows. The reader's
// own edits are bound by MaxBytes alone.
const (
	maxBulletChars    = 120
	maxSectionBullets = 12
)

// exampleListRe matches the openings of an example list inside a bullet.
var exampleListRe = regexp.MustCompile(`(?i)\be\.g\.|\bsuch as\b|\bfor example\b`)

// checkConcise rejects a regenerated profile whose bullets are long, list
// examples, or are too many. Bullets carried over verbatim from current pass,
// and a section may stay as long as it was, so a reader's own wording never
// blocks the nightly run. Both texts are already validated.
func checkConcise(proposed, current string) error {
	before := bulletsBySection(current)
	after := bulletsBySection(proposed)
	for _, section := range Sections {
		kept := map[string]bool{}
		for _, bullet := range before[section] {
			kept[bullet] = true
		}
		if n, limit := len(after[section]), max(maxSectionBullets, len(before[section])); n > limit {
			return fmt.Errorf("section %q has %d bullets; the limit is %d", section, n, limit)
		}
		for _, bullet := range after[section] {
			if kept[bullet] || strings.HasPrefix(bullet, examplePrefix) {
				continue
			}
			if n := utf8.RuneCountInString(bullet); n > maxBulletChars {
				return fmt.Errorf("section %q: bullet is %d characters; the limit is %d: %s", section, n, maxBulletChars, truncate(bullet, 80))
			}
			if exampleListRe.MatchString(bullet) {
				return fmt.Errorf("section %q: bullet lists examples: %s", section, bullet)
			}
		}
	}
	return nil
}

// bulletsBySection maps each section to its bullets' texts, in order.
func bulletsBySection(text string) map[string][]string {
	bullets := map[string][]string{}
	section := ""
	for _, line := range strings.Split(text, "\n") {
		if name, ok := strings.CutPrefix(line, "## "); ok {
			section = strings.TrimSpace(name)
		} else if section != "" && isBullet(line) {
			bullets[section] = append(bullets[section], strings.TrimSpace(line[2:]))
		}
	}
	return bullets
}

// ForModel strips the placeholder bullets, leaving what the reader actually
// wrote.
func ForModel(text string) string {
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		if isBullet(line) && strings.HasPrefix(strings.TrimSpace(line[2:]), examplePrefix) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func isSection(name string) bool {
	for _, s := range Sections {
		if name == s {
			return true
		}
	}
	return false
}

func isBullet(line string) bool {
	return strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ")
}

// ErrNoProfile means no profile has been handed over yet. Enrichment fails
// rather than scoring against nothing.
var ErrNoProfile = errors.New("no preference profile has been stored yet")
