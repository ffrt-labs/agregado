// Package search finds past Stories and Articles: what reached the reader in
// an Edition, its selection and every Story with a Write-up in it
// (CONTEXT.md: "Retrieval is preserved, not built"). Bookmarks are
// never searched; nothing here reads the Bookmarker.
//
// A query is matched two ways and the rankings are fused: semantically, by
// embedding it once and comparing it only with stored vectors of the same
// model, and by keyword over headlines, Write-ups and Article titles. When
// the query cannot be embedded (no embedding route, quota spent) the search
// is keyword only.
package search

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// What a Hit is.
const (
	KindStory   = "story"
	KindArticle = "article"
)

// MaxQueryRunes bounds what is embedded and parsed: a query is a phrase.
const MaxQueryRunes = 200

// DefaultLimit is how many results a search shows.
const DefaultLimit = 20

// rrfK damps the fused ranks (reciprocal rank fusion), so a hit near the
// top of one list does not drown hits found both ways.
const rrfK = 60

// Hit is a Story or an Article in its newest Edition.
type Hit struct {
	Kind, ID string
	// Date is the newest Edition the item was in.
	Date  time.Time
	Title string
	// Lede is a Story's line in that Edition; Summary an Article's stored
	// claims JSON.
	Lede, Summary string
}

// Href is the hit's place in its Edition (#258): a Story's page there, an
// Article's item on the Edition page. An Article in no Edition links to
// its own page.
func (h Hit) Href() string {
	switch {
	case h.Kind == KindStory:
		return digestartifact.EditionStoryPath(h.Date, h.ID)
	case !h.Date.IsZero():
		return digestartifact.EditionItemPath(h.Date, h.ID)
	}
	return "/articles/" + h.ID
}

// Store finds Stories and Articles that were in a persisted Edition, each
// once, at its newest Edition.
type Store interface {
	// Semantic orders by distance to v, comparing only vectors of v.Model.
	Semantic(ctx context.Context, v stories.Vector, limit int) ([]Hit, error)
	// Keyword is full-text search over headlines, Write-ups and Article
	// titles and claims, best match first.
	Keyword(ctx context.Context, query string, limit int) ([]Hit, error)
}

// Embedder embeds the query with the embedding route, as Articles are.
type Embedder interface {
	Embed(ctx context.Context, text string) (stories.Vector, error)
}

type Config struct {
	// Limit is the number of results; 0 is DefaultLimit.
	Limit int
}

type Service struct {
	store    Store
	embedder Embedder
	limit    int
}

// NewService searches store. embedder may be nil: search is then keyword
// only.
func NewService(store Store, embedder Embedder, cfg Config) *Service {
	limit := cfg.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	return &Service{store: store, embedder: embedder, limit: limit}
}

// Results are the fused hits, best first. Semantic says whether the query
// was matched by meaning too.
type Results struct {
	Query    string
	Hits     []Hit
	Semantic bool
}

// Search makes at most one embedding call.
func (s *Service) Search(ctx context.Context, query string) (Results, error) {
	query = Normalize(query)
	out := Results{Query: query}
	if query == "" {
		return out, nil
	}
	var lists [][]Hit
	if s.embedder != nil {
		v, err := s.embedder.Embed(ctx, query)
		if err != nil {
			slog.Warn("search: embedding the query failed; keyword only", "component", "search", "err", err)
		} else {
			hits, err := s.store.Semantic(ctx, v, s.limit)
			if err != nil {
				return out, err
			}
			lists, out.Semantic = append(lists, hits), true
		}
	}
	hits, err := s.store.Keyword(ctx, query, s.limit)
	if err != nil {
		return out, err
	}
	lists = append(lists, hits)
	out.Hits = fuse(lists, s.limit)
	return out, nil
}

// Normalize trims the query, folds its whitespace and cuts it to
// MaxQueryRunes.
func Normalize(query string) string {
	query = strings.Join(strings.Fields(query), " ")
	if r := []rune(query); len(r) > MaxQueryRunes {
		query = strings.TrimSpace(string(r[:MaxQueryRunes]))
	}
	return query
}

// fuse merges ranked lists by reciprocal rank fusion. A hit in several
// lists appears once; ties keep the order hits were first seen.
func fuse(lists [][]Hit, limit int) []Hit {
	type entry struct {
		hit   Hit
		score float64
	}
	byKey := map[string]*entry{}
	var entries []*entry
	for _, list := range lists {
		for rank, h := range list {
			key := h.Kind + ":" + h.ID
			e, ok := byKey[key]
			if !ok {
				e = &entry{hit: h}
				byKey[key] = e
				entries = append(entries, e)
			}
			e.score += 1 / float64(rrfK+rank+1)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].score > entries[j].score })
	var out []Hit
	for _, e := range entries {
		if len(out) == limit {
			break
		}
		out = append(out, e.hit)
	}
	return out
}
