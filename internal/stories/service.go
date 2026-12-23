package stories

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/sources"
)

// Vector is an embedding and the model that made it ("provider:model").
// Vectors of different models are never compared: switching the embedding
// model means re-embedding, or starting a fresh space.
type Vector struct {
	Model  string
	Values []float32
}

// Article is a newly enriched Article to place in a Story.
type Article struct {
	ID, SourceID, Title, Summary string
	PublishedAt                  *time.Time
	// LinksTo is the URL a Roundup item links to (#254), "" for none.
	LinksTo string
	// CanonicalURL is where the Article lives: Roundup items that link to it
	// join its Story.
	CanonicalURL string
}

// Candidate is a recent Article near the new one, Distance being cosine
// distance (0 is identical).
type Candidate struct {
	Member
	Distance float64
}

// NeighbourQuery bounds the nearest-neighbour search: Articles enriched in
// the last Lookback whose Source is an Outlet or Roundup, embedded by the
// same model, at most MaxDistance away, nearest first, at most Limit.
type NeighbourQuery struct {
	MaxDistance float64
	Limit       int
	Lookback    time.Duration
}

// Store keeps embeddings, verdicts and Story membership.
type Store interface {
	// SourceType is the Source's type, "" when untyped.
	SourceType(ctx context.Context, sourceID string) (sources.Type, error)
	SaveEmbedding(ctx context.Context, articleID string, v Vector) error
	Neighbours(ctx context.Context, articleID string, v Vector, q NeighbourQuery) ([]Candidate, error)
	// Linked is the completed Article, other than articleID, whose
	// canonical URL is one of links and whose Source is an Outlet or a
	// Roundup.
	Linked(ctx context.Context, articleID string, links []string) (Member, bool, error)
	// LinkingItems are the completed Roundup items, other than articleID,
	// that link to one of urls and are in no Story yet.
	LinkingItems(ctx context.Context, articleID string, urls []string) ([]Member, error)
	// StoryOf is the Story articleID is in and all its members, in the order
	// they joined; "" and no members when it is in none.
	StoryOf(ctx context.Context, articleID string) (string, []Member, error)
	// Verdict is the cached answer for the pair a < b: of the two, whether
	// the later Article belonged to the Story it was found through the other.
	Verdict(ctx context.Context, a, b string) (same, found bool, err error)
	SaveVerdict(ctx context.Context, a, b string, same bool) error
	// Join puts articleID in neighbourID's Story, creating one holding both
	// when the neighbour has none, and returns the Story's id. It must be
	// serialized: two Articles of one event arriving together must not make
	// two Stories.
	Join(ctx context.Context, articleID, neighbourID string) (string, error)
}

// Embedder embeds the text an Article is matched by.
type Embedder interface {
	Embed(ctx context.Context, text string) (Vector, error)
}

// Report is what the judge reads of one Article.
type Report struct {
	Title, Summary, Published string
}

// Judge confirms whether an Article reports the event a Story's Articles
// share: the cheap model call that keeps "same topic, different event" and
// roundups of several events out (ADR-0014). An Article in no Story yet is
// judged as a Story of one.
type Judge interface {
	Belongs(ctx context.Context, article Report, story []Report) (bool, error)
}

// Matches reports whether article belongs to story. Two Articles that would
// start a Story must each belong with the other: the judge keeps a live blog
// or briefing out of a Story, but accepts an Article that shares one of the
// blog's several events, and such a Story then ties unrelated events.
func Matches(ctx context.Context, judge Judge, article Report, story []Report) (bool, error) {
	yes, err := judge.Belongs(ctx, article, story)
	if err != nil || !yes || len(story) != 1 {
		return yes, err
	}
	return judge.Belongs(ctx, story[0], []Report{article})
}

// Config tunes matching; zero values take the defaults.
type Config struct {
	// MaxDistance skips obvious non-matches before any model call.
	MaxDistance float64
	// Neighbours caps the candidates, so the judge calls per Article.
	Neighbours int
	// Lookback is how recent a neighbour must be.
	Lookback time.Duration
}

// Defaults. 0.45 cosine distance is loose for a multilingual model (bge-m3
// puts translations of one report well under 0.3); the judge does the
// precise work, so the threshold only spares it obvious non-matches.
const (
	DefaultMaxDistance = 0.45
	DefaultNeighbours  = 5
	DefaultLookback    = 72 * time.Hour
)

// maxJudgedMembers bounds the Articles of a Story the judge reads. The first
// ones are kept: they set the event, so a long Story cannot drift from it.
const maxJudgedMembers = 6

// maxEmbedChars bounds the embedded text: title plus claims fit easily.
const maxEmbedChars = 2000

type Service struct {
	store    Store
	embedder Embedder
	judge    Judge
	query    NeighbourQuery
}

func NewService(store Store, embedder Embedder, judge Judge, cfg Config) *Service {
	q := NeighbourQuery{MaxDistance: cfg.MaxDistance, Limit: cfg.Neighbours, Lookback: cfg.Lookback}
	if q.MaxDistance <= 0 {
		q.MaxDistance = DefaultMaxDistance
	}
	if q.Limit <= 0 {
		q.Limit = DefaultNeighbours
	}
	if q.Lookback <= 0 {
		q.Lookback = DefaultLookback
	}
	return &Service{store: store, embedder: embedder, judge: judge, query: q}
}

// Assign embeds a newly enriched Article and, if its Source is an Outlet or
// a Roundup, puts it in the nearest neighbour's Story that the judge
// confirms it belongs to, then brings in the Roundup items that already
// linked to it. It returns the Story's id, "" for none.
//
// Every Article is embedded, a Voice's too: typing its Source later lets
// newer Articles find it, and search over past Editions needs it. Only
// matching is restricted by type.
func (s *Service) Assign(ctx context.Context, a Article) (string, error) {
	vector, err := s.embedder.Embed(ctx, EmbeddingText(a.Title, a.Summary))
	if err != nil {
		return "", fmt.Errorf("embed: %w", err)
	}
	if err := s.store.SaveEmbedding(ctx, a.ID, vector); err != nil {
		return "", fmt.Errorf("save embedding: %w", err)
	}
	typ, err := s.store.SourceType(ctx, a.SourceID)
	if err != nil {
		return "", err
	}
	if a.SourceID == "" || !Joins(typ) {
		return "", nil
	}
	storyID, err := s.place(ctx, a, vector)
	if err != nil {
		return "", err
	}
	return s.joinLinking(ctx, a, storyID)
}

// place puts a in the Story of the Article it links to, else in the
// nearest neighbour's Story the judge confirms. Each Story is judged once and
// as a whole: resembling one member is not enough, so a chain of look-alikes
// cannot mix two events.
func (s *Service) place(ctx context.Context, a Article, vector Vector) (string, error) {
	if storyID, ok, err := s.joinLinked(ctx, a); ok || err != nil {
		return storyID, err
	}
	candidates, err := s.store.Neighbours(ctx, a.ID, vector, s.query)
	if err != nil {
		return "", fmt.Errorf("neighbours: %w", err)
	}
	report := Report{Title: a.Title, Summary: a.Summary, Published: published(a.PublishedAt)}
	rejected := map[string]bool{}
	for _, c := range candidates {
		candidateStory, members, err := s.store.StoryOf(ctx, c.ArticleID)
		if err != nil {
			return "", fmt.Errorf("story of neighbour: %w", err)
		}
		if rejected[candidateStory] {
			continue
		}
		if candidateStory == "" {
			members = []Member{c.Member}
		}
		belongs, err := s.belongs(ctx, a.ID, report, c, members)
		if err != nil {
			return "", err
		}
		if !belongs {
			if candidateStory != "" {
				rejected[candidateStory] = true
			}
			continue
		}
		storyID, err := s.store.Join(ctx, a.ID, c.ArticleID)
		if err != nil {
			return "", fmt.Errorf("join story: %w", err)
		}
		slog.Info("stories: Article joined a Story", "component", "stories", "article_id", a.ID,
			"neighbour_id", c.ArticleID, "story_id", storyID, "distance", c.Distance)
		return storyID, nil
	}
	return "", nil
}

// joinLinking is joinLinked the other way round: Roundup items indexed
// before a, whose link named no Article then, join a's Story now (one is
// created when a has none). The link is the confirmation: no model call.
// An item already in a Story stays there; Stories are never merged.
func (s *Service) joinLinking(ctx context.Context, a Article, storyID string) (string, error) {
	urls := LinkVariants(a.CanonicalURL)
	if urls == nil {
		return storyID, nil
	}
	items, err := s.store.LinkingItems(ctx, a.ID, urls)
	if err != nil {
		return "", fmt.Errorf("linking items: %w", err)
	}
	for _, item := range items {
		if storyID, err = s.store.Join(ctx, item.ArticleID, a.ID); err != nil {
			return "", fmt.Errorf("join story: %w", err)
		}
		slog.Info("stories: Roundup item joined the Story of the Article it links to, which arrived later", "component", "stories",
			"article_id", item.ArticleID, "linked_id", a.ID, "story_id", storyID)
	}
	return storyID, nil
}

// joinLinked puts a Roundup item in the Story of the Article it links to.
// The newsletter's link is the confirmation, so no model call is made
// (#254). ok is false when the link names no Article in the Index.
func (s *Service) joinLinked(ctx context.Context, a Article) (string, bool, error) {
	links := LinkVariants(a.LinksTo)
	if links == nil {
		return "", false, nil
	}
	linked, found, err := s.store.Linked(ctx, a.ID, links)
	if err != nil || !found {
		return "", false, err
	}
	storyID, err := s.store.Join(ctx, a.ID, linked.ArticleID)
	if err != nil {
		return "", false, fmt.Errorf("join story: %w", err)
	}
	slog.Info("stories: Roundup item joined the Story of the Article it links to", "component", "stories",
		"article_id", a.ID, "linked_id", linked.ArticleID, "story_id", storyID)
	return storyID, true, nil
}

// belongs answers from the verdict cache, else asks the judge about members
// and caches the answer under the pair of the Article and c, the neighbour
// its Story was found through, so a retried Article is not judged again. A
// failed call is not cached.
func (s *Service) belongs(ctx context.Context, id string, report Report, c Candidate, members []Member) (bool, error) {
	a, b := id, c.ArticleID
	if b < a {
		a, b = b, a
	}
	return Judged(ctx, s.store, a, b, func(ctx context.Context) (bool, error) {
		if len(members) > maxJudgedMembers {
			members = members[:maxJudgedMembers]
		}
		story := make([]Report, len(members))
		for i, m := range members {
			story[i] = Report{Title: m.Title, Summary: m.Summary, Published: published(m.PublishedAt)}
		}
		yes, err := Matches(ctx, s.judge, report, story)
		if err != nil {
			return false, fmt.Errorf("story match: %w", err)
		}
		return yes, nil
	})
}

func published(t *time.Time) string {
	if t == nil {
		return "unknown"
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

// EmbeddingText is what an Article is matched by: its title and its
// Summary's claims, one per line. A Summary that is not structured (the lead
// extract) is used as it is.
func EmbeddingText(title, summary string) string {
	const partialMarker = "[content: partial]\n"
	body := strings.TrimPrefix(summary, partialMarker)
	var s struct {
		Claims []string `json:"claims"`
	}
	lines := []string{strings.TrimSpace(title)}
	if err := json.Unmarshal([]byte(body), &s); err == nil && len(s.Claims) > 0 {
		lines = append(lines, s.Claims...)
	} else if body = strings.TrimSpace(body); body != "" {
		lines = append(lines, body)
	}
	text := strings.Join(lines, "\n")
	if r := []rune(text); len(r) > maxEmbedChars {
		text = string(r[:maxEmbedChars])
	}
	return text
}
