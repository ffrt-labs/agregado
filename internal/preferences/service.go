package preferences

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
)

// Source records who wrote a stored version: the reader in the PWA (or a
// scripted PUT), or the nightly regeneration.
const (
	SourceManual      = "manual"
	SourceRegenerated = "regenerated"
)

type Store interface {
	// Current returns the latest stored profile, or ErrNoProfile.
	Current(ctx context.Context) (string, error)
	// Save stores text as the newest version unless it equals the current
	// one, and reports whether it did.
	Save(ctx context.Context, text, source string) (bool, error)
	// Versions returns up to limit stored versions, newest first.
	Versions(ctx context.Context, limit int) ([]Version, error)
	// Version returns one stored version, or ErrNoVersion.
	Version(ctx context.Context, id int64) (Version, error)
}

// Version is one accepted PREFERENCES.md. The newest is the one in force.
type Version struct {
	ID        int64
	Content   string
	Source    string
	CreatedAt time.Time
}

// ErrNoVersion is returned for a version id that was never stored.
var ErrNoVersion = errors.New("no such preference profile version")

// maxVersions bounds the PWA's version list. Older versions stay stored.
const maxVersions = 50

type Signals interface {
	Signals(ctx context.Context) ([]preferenceexport.Signal, error)
}

// Rewriter makes the model calls that regenerate the whole profile from the
// current one plus rendered Reader evidence.
type Rewriter interface {
	RegeneratePreferences(ctx context.Context, current, evidence string) (string, error)
	// RevisePreferences asks again after an answer was rejected, giving the
	// model that answer and the reason.
	RevisePreferences(ctx context.Context, current, evidence, rejected, reason string) (string, error)
}

// maxSignals bounds the evidence in one regeneration prompt. Votes are kept
// first because they are strong evidence; Opens fill what is left, newest
// first.
const maxSignals = 300

// maxSummaryChars bounds each Signal's Summary in the evidence.
const maxSummaryChars = 300

type Service struct {
	store    Store
	signals  Signals
	rewriter Rewriter
}

func NewService(store Store, signals Signals, rewriter Rewriter) *Service {
	return &Service{store: store, signals: signals, rewriter: rewriter}
}

// Read returns the accepted profile as the scorer sees it. It satisfies
// articleindex.Preferences.
func (s *Service) Read(ctx context.Context) (string, error) {
	text, err := s.store.Current(ctx)
	if err != nil {
		return "", err
	}
	return ForModel(text), nil
}

// Current returns the accepted profile as stored, placeholders included.
func (s *Service) Current(ctx context.Context) (string, error) {
	return s.store.Current(ctx)
}

// Replace validates and stores a hand-edited profile.
func (s *Service) Replace(ctx context.Context, text string) (string, bool, error) {
	valid, err := Validate(text)
	if err != nil {
		return "", false, &InvalidError{err}
	}
	changed, err := s.store.Save(ctx, valid, SourceManual)
	return valid, changed, err
}

// Versions lists the newest stored versions, newest (current) first.
func (s *Service) Versions(ctx context.Context) ([]Version, error) {
	return s.store.Versions(ctx, maxVersions)
}

// Restore makes an earlier version current again by saving its content as a
// new manual version (ADR-0015), so the version it replaces stays
// restorable. Restoring the current version changes nothing.
func (s *Service) Restore(ctx context.Context, id int64) (bool, error) {
	v, err := s.store.Version(ctx, id)
	if err != nil {
		return false, err
	}
	return s.store.Save(ctx, v.Content, SourceManual)
}

// Result is a regeneration's outcome. Previous is the profile it started
// from, so n8n can describe a change without holding the profile itself.
type Result struct {
	Profile  string `json:"profile"`
	Previous string `json:"previous"`
	Changed  bool   `json:"changed"`
	Signals  int    `json:"signals"`
}

// Regenerate rewrites the accepted profile from the Reader's evidence. With no
// evidence it changes nothing and makes no model call, so a hand-seeded
// profile survives a cold start. Output that fails validation or
// checkConcise is asked for once more; if that fails too, it is rejected and
// the accepted profile stays in place. A failed call is not repeated.
func (s *Service) Regenerate(ctx context.Context) (Result, error) {
	current, err := s.store.Current(ctx)
	if err != nil {
		return Result{}, err
	}
	signals, err := s.signals.Signals(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("load signals: %w", err)
	}
	if len(signals) == 0 {
		return Result{Profile: current, Previous: current}, nil
	}

	signals = boundSignals(signals)
	rendered := Evidence(signals)
	proposed, err := s.rewriter.RegeneratePreferences(ctx, current, rendered)
	if err != nil {
		return Result{}, fmt.Errorf("regenerate: %w", err)
	}
	valid, err := accept(proposed, current)
	if err != nil {
		// The reason can quote the rejected answer, which is private, so it
		// goes to the model and not in this line.
		slog.WarnContext(ctx, "preferences: regenerated profile rejected, asking once more", "component", "preferences")
		proposed, callErr := s.rewriter.RevisePreferences(ctx, current, rendered, proposed, err.Error())
		if callErr != nil {
			return Result{}, fmt.Errorf("regenerate again: %w", callErr)
		}
		if valid, err = accept(proposed, current); err != nil {
			return Result{}, rejected(err)
		}
	}
	changed, err := s.store.Save(ctx, valid, SourceRegenerated)
	if err != nil {
		return Result{}, err
	}
	return Result{Profile: valid, Previous: current, Changed: changed, Signals: len(signals)}, nil
}

// accept holds a model's answer to every rule for a regenerated profile and
// returns it as it would be stored.
func accept(proposed, current string) (string, error) {
	valid, err := Validate(proposed)
	if err != nil {
		return "", err
	}
	return valid, checkConcise(valid, current)
}

func rejected(err error) error {
	return evidence.Mark(fmt.Errorf("regenerated profile rejected: %w", err), evidence.ModelAnswerUnusable, evidence.Unknown)
}

// boundSignals keeps every vote before any Open, then the newest Opens, up to
// maxSignals.
func boundSignals(signals []preferenceexport.Signal) []preferenceexport.Signal {
	sorted := append([]preferenceexport.Signal(nil), signals...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if (a.Vote != "") != (b.Vote != "") {
			return a.Vote != ""
		}
		if a.OpenedAt == nil || b.OpenedAt == nil {
			return a.OpenedAt != nil
		}
		return a.OpenedAt.After(*b.OpenedAt)
	})
	if len(sorted) > maxSignals {
		sorted = sorted[:maxSignals]
	}
	return sorted
}

// Evidence renders signals as one line each, labelled by strength. An Article
// with both a vote and an Open is labelled by its vote: the Open adds nothing.
// A Story is one line: its headline, tag, Sources, Coverage and section.
func Evidence(signals []preferenceexport.Signal) string {
	var b strings.Builder
	for _, sig := range signals {
		label := "opened (weak +)"
		switch sig.Vote {
		case "up":
			label = "voted up (strong +)"
		case "down":
			label = "voted down (strong -)"
		}
		if sig.Kind == preferenceexport.KindStory {
			fmt.Fprintf(&b, "- [%s] Story: %s", label, sig.Title)
			if len(sig.Tags) > 0 {
				fmt.Fprintf(&b, " | tag: %s", strings.Join(sig.Tags, ", "))
			}
			if len(sig.Sources) > 0 {
				fmt.Fprintf(&b, " | sources: %s", strings.Join(sig.Sources, ", "))
			}
			fmt.Fprintf(&b, " | coverage: %d", sig.Coverage)
			if sig.Section != "" {
				fmt.Fprintf(&b, " | section: %s", sig.Section)
			}
			b.WriteString("\n")
			continue
		}
		fmt.Fprintf(&b, "- [%s] %s", label, sig.Title)
		if len(sig.Tags) > 0 {
			fmt.Fprintf(&b, " | tags: %s", strings.Join(sig.Tags, ", "))
		}
		if sig.SourceID != "" {
			fmt.Fprintf(&b, " | source: %s", sig.SourceID)
		}
		if summary := truncate(strings.Join(strings.Fields(sig.Summary), " "), maxSummaryChars); summary != "" {
			fmt.Fprintf(&b, " | summary: %s", summary)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// InvalidError wraps a validation failure so the handler can answer 400.
type InvalidError struct{ Err error }

func (e *InvalidError) Error() string { return e.Err.Error() }
func (e *InvalidError) Unwrap() error { return e.Err }
