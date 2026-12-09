// Package threads finds the Thread a Story belongs to (#257, CONTEXT.md:
// Thread): when a Story is first written for an Edition, the nearest
// Stories of the last 14 days of Editions are found by embedding, and a
// model call confirms whether the new Story continues one of them. A Story
// continues at most one earlier Story; only the newer Story points back, so
// earlier Stories, and their frozen Write-ups, are never changed.
package threads

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// Earlier is a Story of a past Edition and its Write-up there.
type Earlier = writeups.Previous

// State is what is known of a Story's Thread before an Edition is built.
type State struct {
	// Continues is the earlier Story it continues, "" for none.
	Continues string
	// WrittenBefore is true when the Story already has a Write-up in an
	// Edition before this one: it was published without a Thread, and a
	// published Story is never changed.
	WrittenBefore bool
}

// Query bounds the search for earlier Stories: those with a Write-up in an
// Edition dated in [Since, Before), created before the Story, embedded by
// the same model, at most MaxDistance away, nearest first, at most Limit.
type Query struct {
	Since, Before time.Time
	MaxDistance   float64
	Limit         int
}

// Store keeps Story embeddings, continuation verdicts and the Thread links.
type Store interface {
	State(ctx context.Context, storyID string, day time.Time) (State, error)
	// Earlier is the Story's newest Write-up in a saved Edition before day.
	Earlier(ctx context.Context, storyID string, before time.Time) (Earlier, bool, error)
	// MemberEmbeddings are the Story's member Articles' embeddings.
	MemberEmbeddings(ctx context.Context, storyID string) ([]stories.Vector, error)
	SaveStoryEmbedding(ctx context.Context, storyID string, v stories.Vector) error
	Nearest(ctx context.Context, storyID string, v stories.Vector, q Query) ([]Earlier, error)
	// Verdict is the cached answer to "does newer continue earlier?".
	Verdict(ctx context.Context, newer, earlier string) (continues, found bool, err error)
	SaveVerdict(ctx context.Context, newer, earlier string, continues bool) error
	// Continue points newer at earlier unless newer already continues a
	// Story, and returns the Story newer continues.
	Continue(ctx context.Context, newer, earlier string) (string, error)
}

// Report is what the judge reads of one Story.
type Report struct {
	Title, Summary, Date string
}

// Judge confirms whether newer is a new development of the event earlier
// reported. The same topic but another event is no (#257 acceptance).
type Judge interface {
	Continues(ctx context.Context, earlier, newer Report) (bool, error)
}

// Config tunes the search; zero values take the defaults.
type Config struct {
	MaxDistance float64
	Candidates  int
}

// Defaults. A Thread's days share actors and place but report different
// developments, so their Stories sit further apart than one event's
// Articles: the threshold is as loose as same-event matching's and the
// judge does the precise work.
const (
	DefaultMaxDistance = 0.45
	DefaultCandidates  = 3
	// Lookback is how far back a Thread's previous Story may be.
	Lookback = 14 * 24 * time.Hour
)

type Service struct {
	store Store
	judge Judge
	cfg   Config
}

func NewService(store Store, judge Judge, cfg Config) *Service {
	if cfg.MaxDistance <= 0 {
		cfg.MaxDistance = DefaultMaxDistance
	}
	if cfg.Candidates <= 0 {
		cfg.Candidates = DefaultCandidates
	}
	return &Service{store: store, judge: judge, cfg: cfg}
}

// Previous is the earlier Story s continues, with its Write-up, or nil.
// A Story already in a Thread keeps it without a model call; a Story first
// written for day is matched once against the Stories of past Editions and
// linked to the nearest one the judge confirms.
func (s *Service) Previous(ctx context.Context, day time.Time, story writeups.Story) (*writeups.Previous, error) {
	state, err := s.store.State(ctx, story.ID, day)
	if err != nil {
		return nil, err
	}
	if state.Continues != "" {
		return s.earlier(ctx, state.Continues, day)
	}
	if state.WrittenBefore {
		return nil, nil
	}
	members, err := s.store.MemberEmbeddings(ctx, story.ID)
	if err != nil {
		return nil, fmt.Errorf("member embeddings: %w", err)
	}
	vector, ok := Mean(members)
	if !ok {
		return nil, nil
	}
	if err := s.store.SaveStoryEmbedding(ctx, story.ID, vector); err != nil {
		return nil, fmt.Errorf("save story embedding: %w", err)
	}
	candidates, err := s.store.Nearest(ctx, story.ID, vector, Query{
		Since: day.Add(-Lookback), Before: day, MaxDistance: s.cfg.MaxDistance, Limit: s.cfg.Candidates})
	if err != nil {
		return nil, fmt.Errorf("nearest stories: %w", err)
	}
	newer := NewerReport(day, story)
	for _, c := range candidates {
		yes, err := s.continues(ctx, story.ID, newer, c)
		if err != nil {
			return nil, err
		}
		if !yes {
			continue
		}
		linked, err := s.store.Continue(ctx, story.ID, c.StoryID)
		if err != nil {
			return nil, fmt.Errorf("link thread: %w", err)
		}
		slog.Info("threads: Story continues an earlier Story", "component", "threads",
			"story_id", story.ID, "continues", linked, "date", day.Format("2006-01-02"))
		if linked != c.StoryID {
			return s.earlier(ctx, linked, day)
		}
		return &c, nil
	}
	return nil, nil
}

func (s *Service) earlier(ctx context.Context, storyID string, day time.Time) (*writeups.Previous, error) {
	e, found, err := s.store.Earlier(ctx, storyID, day)
	if err != nil || !found {
		return nil, err
	}
	return &e, nil
}

// continues answers from the verdict cache, else asks the judge and caches
// the answer. A failed call is not cached.
func (s *Service) continues(ctx context.Context, storyID string, newer Report, c Earlier) (bool, error) {
	if yes, found, err := s.store.Verdict(ctx, storyID, c.StoryID); err != nil || found {
		return yes, err
	}
	yes, err := s.judge.Continues(ctx, EarlierReport(c), newer)
	if err != nil {
		return false, fmt.Errorf("continuation: %w", err)
	}
	return yes, s.store.SaveVerdict(ctx, storyID, c.StoryID, yes)
}

// NewerReport is the new Story as its headline Article tells it.
func NewerReport(day time.Time, story writeups.Story) Report {
	headline := stories.Headline(story.Members)
	return Report{Title: headline.Title, Summary: headline.Summary, Date: day.Format("2006-01-02")}
}

// EarlierReport is the earlier Story as its Write-up told it: the first
// Source's title and the summary, one line per paragraph.
func EarlierReport(e Earlier) Report {
	r := Report{Date: e.Date.Format("2006-01-02")}
	if len(e.WriteUp.Sources) > 0 {
		r.Title = e.WriteUp.Sources[0].Title
	}
	var paragraphs []string
	for _, p := range e.WriteUp.Summary {
		var sentences []string
		for _, c := range p {
			if t := strings.TrimSpace(c.Text); t != "" {
				sentences = append(sentences, t)
			}
		}
		if len(sentences) > 0 {
			paragraphs = append(paragraphs, strings.Join(sentences, " "))
		}
	}
	r.Summary = strings.Join(paragraphs, "\n")
	return r
}

// Mean is a Story's embedding: the mean of its members' vectors of the
// model most of them were embedded by (ties go to the model named first),
// since vectors of different models are not comparable. ok is false with
// no vectors.
func Mean(vectors []stories.Vector) (stories.Vector, bool) {
	count := map[string]int{}
	for _, v := range vectors {
		if len(v.Values) > 0 {
			count[v.Model]++
		}
	}
	if len(count) == 0 {
		return stories.Vector{}, false
	}
	models := make([]string, 0, len(count))
	for m := range count {
		models = append(models, m)
	}
	sort.Slice(models, func(i, j int) bool {
		if count[models[i]] != count[models[j]] {
			return count[models[i]] > count[models[j]]
		}
		return models[i] < models[j]
	})
	model := models[0]
	var sum []float64
	n := 0
	for _, v := range vectors {
		if v.Model != model || len(v.Values) == 0 {
			continue
		}
		if sum == nil {
			sum = make([]float64, len(v.Values))
		}
		if len(v.Values) != len(sum) {
			continue // a corrupt row; one model has one dimension
		}
		for i, x := range v.Values {
			sum[i] += float64(x)
		}
		n++
	}
	mean := make([]float32, len(sum))
	for i, x := range sum {
		mean[i] = float32(x / float64(n))
	}
	return stories.Vector{Model: model, Values: mean}, true
}
