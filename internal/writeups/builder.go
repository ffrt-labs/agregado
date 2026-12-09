package writeups

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/textutil"
)

// Model writes a draft Write-up from the Story's Articles (the write_up
// operation, internal/ai).
type Model interface {
	WriteUp(ctx context.Context, in Input) (Draft, error)
}

// ContentReader reads a member Article's content for one build (Reader).
type ContentReader interface {
	Read(ctx context.Context, m stories.Member) Content
}

// Store keeps Write-ups by Edition date and Story. A saved Write-up is never
// changed: SaveWriteUp of a (date, Story) already saved returns the saved
// one, so two concurrent builds agree on one.
type Store interface {
	WriteUps(ctx context.Context, day time.Time) (map[string]WriteUp, error)
	SaveWriteUp(ctx context.Context, day time.Time, w WriteUp) (WriteUp, error)
}

// Config bounds a build. Zero values take the defaults.
type Config struct {
	// Concurrency is how many Write-ups are written at once.
	Concurrency int
	// Budget is how long a build may keep starting Write-ups; a Story not
	// started by then has none in this build (the Digest is not held up).
	Budget time.Duration
}

const (
	DefaultConcurrency = 3
	DefaultBudget      = 8 * time.Minute
	// maxArticleChars and maxInputChars bound the content one call reads.
	maxArticleChars = 6000
	maxInputChars   = 48000
)

// Threads finds the earlier Story a Story continues (internal/threads),
// nil for none.
type Threads interface {
	Previous(ctx context.Context, day time.Time, s Story) (*Previous, error)
}

// Option configures an optional Builder seam.
type Option func(*Builder)

// WithThreads writes a Story that continues an earlier one from that
// Story's Write-up too, so it tells what is new (#257). Without it no
// Story is in a Thread.
func WithThreads(t Threads) Option {
	return func(b *Builder) { b.threads = t }
}

// Builder writes the Write-ups of one Edition.
type Builder struct {
	model   Model
	reader  ContentReader
	store   Store
	threads Threads
	cfg     Config
}

func NewBuilder(model Model, reader ContentReader, store Store, cfg Config, opts ...Option) *Builder {
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = DefaultConcurrency
	}
	if cfg.Budget <= 0 {
		cfg.Budget = DefaultBudget
	}
	b := &Builder{model: model, reader: reader, store: store, cfg: cfg}
	for _, opt := range opts {
		opt(b)
	}
	return b
}

// Build gives every Story a Write-up for day, in the order given (the
// Digest's Stories first), and returns the date's Write-ups by Story id.
// Each Write-up is saved as soon as it is written, so a retried build
// resumes rather than rewrites, and a Story already written for day keeps
// its Write-up. A Story whose Write-up fails, or is not started within the
// budget, has none; only failing to read the saved ones is an error.
func (b *Builder) Build(ctx context.Context, day time.Time, list []Story) (map[string]WriteUp, error) {
	saved, err := b.store.WriteUps(ctx, day)
	if err != nil {
		return nil, err
	}
	out := map[string]WriteUp{}
	var todo []Story
	for _, s := range list {
		if w, ok := saved[s.ID]; ok {
			out[s.ID] = w
		} else {
			todo = append(todo, s)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, b.cfg.Budget)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, b.cfg.Concurrency)
	start := time.Now()
	for _, s := range todo {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(s Story) {
			defer wg.Done()
			defer func() { <-slots }()
			w, err := b.write(ctx, day, s)
			if err != nil {
				slog.Warn("writeups: Write-up failed", "component", "writeups", "date", day.Format("2006-01-02"), "story_id", s.ID, "err", err)
				return
			}
			mu.Lock()
			out[s.ID] = w
			mu.Unlock()
		}(s)
	}
	wg.Wait()
	slog.Info("writeups: Edition written", "component", "writeups", "date", day.Format("2006-01-02"),
		"stories", len(list), "already_written", len(list)-len(todo), "written", len(out)-(len(list)-len(todo)),
		"missing", len(list)-len(out), "elapsed", time.Since(start).String())
	return out, nil
}

func (b *Builder) write(ctx context.Context, day time.Time, s Story) (WriteUp, error) {
	in := b.input(ctx, s)
	in.Previous = b.previous(ctx, day, s)
	draft, err := b.model.WriteUp(ctx, in)
	if err != nil {
		return WriteUp{}, err
	}
	w, err := Validate(s, in, draft)
	if err != nil {
		return WriteUp{}, err
	}
	if p := in.Previous; p != nil {
		w.UpdateTo = &ThreadLink{StoryID: p.StoryID, Date: p.Date.Format("2006-01-02")}
	}
	return b.store.SaveWriteUp(ctx, day, w)
}

// previous is the earlier Story s continues. A failed lookup costs only the
// Thread: the Write-up is written as a Story of its own.
func (b *Builder) previous(ctx context.Context, day time.Time, s Story) *Previous {
	if b.threads == nil {
		return nil
	}
	p, err := b.threads.Previous(ctx, day, s)
	if err != nil {
		slog.Warn("writeups: Thread lookup failed, writing without it", "component", "writeups",
			"date", day.Format("2006-01-02"), "story_id", s.ID, "err", err)
		return nil
	}
	return p
}

// input reads each member's content under a ref, and its images.
func (b *Builder) input(ctx context.Context, s Story) Input {
	var in Input
	perArticle := maxArticleChars
	if n := len(s.Members); n > 0 && maxInputChars/n < perArticle {
		perArticle = maxInputChars / n
	}
	for i, m := range s.Members {
		content := b.reader.Read(ctx, m)
		ref := fmt.Sprintf("A%d", i+1)
		published := ""
		if m.PublishedAt != nil {
			published = m.PublishedAt.UTC().Format("2006-01-02")
		}
		source := m.SourceTitle
		if source == "" {
			source = "Source " + m.SourceID
		}
		in.Articles = append(in.Articles, InputArticle{Ref: ref, ArticleID: m.ArticleID, Source: source, Title: m.Title,
			Published: published, Content: textutil.Truncate(content.Text, perArticle)})
		for _, p := range content.Images {
			in.Images = append(in.Images, InputImage{Ref: fmt.Sprintf("I%d", len(in.Images)+1), ArticleRef: ref, URL: p.URL, Alt: p.Alt})
		}
	}
	return in
}
