// Package sources knows each Source's type: Outlet, Voice, Roundup
// or Listings (CONTEXT.md). A Source is a Miniflux feed (ADR-0006), so its id is the
// Miniflux feed id, which n8n sends with every Article as source_id (#252).
// The type is set by the reader in the PWA's Settings; a Source never typed
// is judged as a Voice.
package sources

import (
	"context"
	"fmt"
	"sort"
)

// Type decides how a Source's Articles are judged.
type Type string

const (
	Outlet  Type = "outlet"
	Voice   Type = "voice"
	Roundup Type = "roundup"
	// Listings issues become Happenings, never Articles (ADR-0018).
	Listings Type = "listings"
)

// Types are the Source types, in the order the PWA offers them.
var Types = []Type{Outlet, Voice, Roundup, Listings}

// Parse accepts one of Types exactly.
func Parse(s string) (Type, error) {
	for _, t := range Types {
		if string(t) == s {
			return t, nil
		}
	}
	return "", fmt.Errorf("unknown Source type %q; want outlet, voice, roundup or listings", s)
}

// Feed is a Source as the Reader lists it.
type Feed struct {
	ID, Title, FeedURL string
}

// Typed is a stored type. Title is the Source's title when it was typed, so a
// typed Source still has a name when the Reader can't be asked.
type Typed struct {
	ID    string
	Type  Type
	Title string
}

// Source is a Feed with its type; Type is "" until the reader sets one.
type Source struct {
	ID, Title, FeedURL string
	Type               Type
}

// Effective is the type the Source is judged as: an untyped Source is a Voice.
func (s Source) Effective() Type {
	if s.Type == "" {
		return Voice
	}
	return s.Type
}

// Store keeps the reader's Source types.
type Store interface {
	Types(ctx context.Context) ([]Typed, error)
	SetType(ctx context.Context, typed Typed) error
}

// List joins the Reader's feeds with the stored types. Untyped Sources come
// first, as they are the ones to act on; then by title. A typed Source the
// Reader no longer lists is kept, under its stored title.
func List(feeds []Feed, stored []Typed) []Source {
	byID := map[string]Typed{}
	for _, t := range stored {
		byID[t.ID] = t
	}
	seen := map[string]bool{}
	var out []Source
	for _, f := range feeds {
		seen[f.ID] = true
		out = append(out, Source{ID: f.ID, Title: f.Title, FeedURL: f.FeedURL, Type: byID[f.ID].Type})
	}
	for _, t := range stored {
		if !seen[t.ID] {
			out = append(out, Source{ID: t.ID, Title: t.Title, Type: t.Type})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Type == "") != (b.Type == "") {
			return a.Type == ""
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.ID < b.ID
	})
	return out
}

// Counts is the number of Sources of each type. Untyped Sources are counted
// apart, though they are judged as Voices.
type Counts struct {
	Outlet, Voice, Roundup, Listings, Untyped int
}

func Count(list []Source) Counts {
	var c Counts
	for _, s := range list {
		switch s.Type {
		case Outlet:
			c.Outlet++
		case Voice:
			c.Voice++
		case Roundup:
			c.Roundup++
		case Listings:
			c.Listings++
		default:
			c.Untyped++
		}
	}
	return c
}
