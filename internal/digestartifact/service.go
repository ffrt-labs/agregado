// Package digestartifact owns the persisted, daily Digest. It intentionally
// has no scheduler or delivery code: n8n chooses when to retrieve/send it.
package digestartifact

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/telemetry"
)

// Article is a For you candidate: an Article, or a Story (Kind "story")
// standing in for its member Articles. It is persisted as JSON in
// digest_artifacts.selection, so the Story fields are omitted when empty and
// an Article saved before Stories reads back unchanged.
type Article struct {
	ID, CanonicalURL, Title, Summary, Source, Author string
	Score                                            int
	Topics                                           []string
	// Kind is KindStory for a Story; "" for an Article.
	Kind string `json:",omitempty"`
	// Coverage is how many distinct Sources reported a Story.
	Coverage int `json:",omitempty"`
	// Sources are a Story's Source titles, headline's first.
	Sources []string `json:",omitempty"`
	// Skipped marks a Story most of whose Articles are Skipped (#255). It
	// only keeps the Story out of Headlines, so it is not persisted.
	Skipped bool `json:"-"`
}

// KindStory marks a Story candidate.
const KindStory = "story"

// IsStory reports whether a is a Story rather than an Article.
func (a Article) IsStory() bool { return a.Kind == KindStory }

type Candidate struct {
	Article
	Exploration bool
}

// Choice is one selected Article. The frontier model returns only IDs; the
// human-facing text comes from the Article itself, not from the selection call.
type Choice struct {
	ArticleID string `json:"article_id"`
}
type Item struct {
	Candidate
	ReadURL string
	// Section is the Digest section the item is in (#255): SectionHeadlines
	// or SectionForYou. An item saved before Headlines has none and is For
	// you.
	Section string `json:",omitempty"`
	// MatchesInterests marks a Headline that also qualified for For you.
	MatchesInterests bool `json:",omitempty"`
	// Lede is a Story's line in the email: the first sentence of its
	// Write-up for this Edition (#256), "" when it has none.
	Lede string `json:",omitempty"`
	// UpdateURL is, for a Story that continues an earlier one in its
	// Thread, the earlier Story's page in its Edition (#257); "" otherwise.
	UpdateURL string `json:",omitempty"`
	// SeenOn is, for a Story an earlier Digest already showed, the date of
	// the latest that did, and SeenURL its page in that Edition; nil and ""
	// otherwise.
	SeenOn  *time.Time `json:",omitempty"`
	SeenURL string     `json:",omitempty"`
}

// The Digest's two sections (CONTEXT.md: Digest). An item is in one only.
const (
	SectionHeadlines = "headlines"
	SectionForYou    = "for_you"
)

// SectionLabel is a section's name as the reader sees it. An item saved
// before Headlines, or a Story in no Digest, has no section: For you.
func SectionLabel(section string) string {
	if section == SectionHeadlines {
		return "Headlines"
	}
	return "For you"
}

// InHeadlines reports whether the item is a Headline rather than For you.
func (i Item) InHeadlines() bool { return i.Section == SectionHeadlines }

// WindowStart/WindowEnd are the Enrichment window the candidates came from;
// the next Digest's window starts at this one's WindowEnd. EmptyReason is set
// only on an artifact with no items, which is never persisted.
type Artifact struct {
	ID                                            string
	Date                                          time.Time
	Subject, HTML, Text                           string
	Items                                         []Item
	CandidateCount, FloorPassCount, SelectedCount int
	WindowStart, WindowEnd                        time.Time
	EmptyReason                                   string
	// Weekend is the weekend block (#291), nil when the Digest has none. It
	// is frozen as HTML and Text show it: only a Digest being built has it.
	Weekend *WeekendBlock `json:"-"`
}

// Pool is the Articles whose Enrichment completed in [Since, Until): Since is
// the previous persisted Digest's WindowEnd, bounded by the fallback lookback.
//
// Stories are the Stories with a member enriched in the window, each
// with all its members. Those with at least MinCoverage Sources (0 means
// stories.DefaultMinCoverage) are Stories: they replace their members.
type Pool struct {
	Since, Until time.Time
	Articles     []Article
	Stories      []WindowStory
	MinCoverage  int
	// Headlines are the Settings that pick the Headlines; zero fields take
	// DefaultHeadlineRules.
	Headlines HeadlineRules
}

// WindowStory is a Story with a member enriched in the window: the Articles
// found to report one event (internal/stories).
type WindowStory struct {
	ID      string
	Members []stories.Member
	// SeenOn is the date of the latest earlier Digest that showed the Story
	// as an item, zero for none. A Story that only had a Write-up in an
	// Edition was not shown.
	SeenOn time.Time
}

// FallbackLookback bounds the candidate window when there is no previous
// Digest, or the previous one is older than this (e.g. after an outage).
const FallbackLookback = 72 * time.Hour

type Store interface {
	Candidates(ctx context.Context, day time.Time, lookback time.Duration) (Pool, error)
	Find(context.Context, time.Time) (Artifact, bool, error)
	Save(context.Context, Artifact) (Artifact, bool, error)
}

// Frontier is deliberately one call: it orders the prepared candidates and
// writes each selection's explanation together.
type Frontier interface {
	Select(context.Context, []Candidate) ([]Choice, error)
}

// Writer writes the Write-ups of an Edition (internal/writeups): every
// Story given, in order, and returns what the email shows of each written
// Story by Story id. A Story it could not write is absent; an error means
// none can be trusted and the Edition is not saved.
type Writer interface {
	WriteUps(ctx context.Context, day time.Time, stories []WindowStory) (map[string]Written, error)
}

// Written is what the email shows of a Story's Write-up: its lede, and the
// earlier Story it continues in its Thread (#257), nil for none.
type Written struct {
	Lede     string
	UpdateTo *Thread
}

// Thread names the earlier Story a Story continues and the Edition whose
// page shows it.
type Thread struct {
	StoryID string
	Date    time.Time
}

// WithWriter gives every Story in the window a Write-up when the Digest is
// built (#256). Without it Stories have none and show their headline
// Article's claims.
func WithWriter(w Writer) Option {
	return func(s *Service) { s.writer = w }
}

type Service struct {
	store      Store
	frontier   Frontier
	writer     Writer
	baseURL    string
	floor, max int
	tracer     trace.Tracer
	scores     telemetry.ScoreSink

	happenings      Happenings
	weekendSettings WeekendSettings
	exclusions      Exclusions
}

// SelectedScore is the Langfuse score name, on each candidate's Article
// trace, for whether a saved Digest chose that candidate.
const SelectedScore = "selected"

// WithScoreSink sends a `selected` score to each candidate's Article trace
// once a non-empty Digest is saved. Without it (or with nil) scores are
// discarded.
func WithScoreSink(sink telemetry.ScoreSink) Option {
	return func(s *Service) { s.scores = sink }
}

// Option configures an optional Service seam.
type Option func(*Service)

// WithTracerProvider records each computed Digest as one Langfuse trace.
// Without it (or with nil) the Service's tracer is a no-op.
func WithTracerProvider(tp trace.TracerProvider) Option {
	return func(s *Service) {
		if tp != nil {
			s.tracer = tp.Tracer(telemetry.TracerName)
		}
	}
}

func NewService(store Store, frontier Frontier, baseURL string, floor, max int, opts ...Option) *Service {
	if max <= 0 || max > 10 {
		max = 10
	}
	if floor <= 0 {
		floor = 3
	}
	s := &Service{store: store, frontier: frontier, baseURL: strings.TrimSuffix(baseURL, "/"), floor: floor, max: max,
		tracer: noop.NewTracerProvider().Tracer(telemetry.TracerName)}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// ForDate's intermediate steps are logged at Info — the frontier call in
// particular can legitimately run for tens of seconds to several minutes
// (a single request scoring/explaining several candidates against a
// reasoning model), so a live `docker logs` tail should be able to show
// that it's in flight rather than going silent until it finally succeeds or
// times out (agregado#145's live verification hit exactly that gap: a 90s
// wait with no visibility into how far the request had gotten).
func (s *Service) ForDate(ctx context.Context, day time.Time) (Artifact, bool, error) {
	day = date(day)
	if saved, ok, err := s.store.Find(ctx, day); err != nil || ok {
		return saved, false, err
	}
	// The trace opens only once the Digest has to be computed: a saved
	// artifact is served without a model call, so it leaves no trace. The key
	// is the date ID, fixed before Save swaps in the stored UUID.
	id := day.Format("20060102")
	ctx, span := telemetry.StartTrace(ctx, s.tracer, "digest", telemetry.DigestKey(id),
		telemetry.TraceMetadata("artifact_id").String(id))
	defer span.End()
	artifact, created, err := s.compute(ctx, span, day)
	if err != nil {
		telemetry.Fail(span, err.Error())
		return artifact, created, err
	}
	chosen := make([]string, len(artifact.Items))
	for i, item := range artifact.Items {
		chosen[i] = item.ID
	}
	span.SetAttributes(
		attribute.String(telemetry.AttrObsOutput, jsonIDs(chosen)),
		telemetry.TraceMetadata("selected_count").Int(artifact.SelectedCount),
	)
	if artifact.EmptyReason != "" {
		span.SetAttributes(telemetry.TraceMetadata("empty_reason").String(artifact.EmptyReason))
	}
	return artifact, created, nil
}

// compute builds and saves the Digest for day. What the select call is given
// goes on span as soon as it is known, so a failed call still shows it.
func (s *Service) compute(ctx context.Context, span trace.Span, day time.Time) (Artifact, bool, error) {
	dateStr := day.Format("2006-01-02")
	pool, err := s.store.Candidates(ctx, day, FallbackLookback)
	if err != nil {
		return Artifact{}, false, err
	}
	pool.Articles = s.leaveOut(ctx, day, pool.Articles)
	pooled := withStories(pool)
	headlines := Headlines(pooled, pool.Headlines)
	candidates := uniqueAndDiverse(without(pooled, headlines), s.floor, s.max)
	candidateIDs := make([]string, len(candidates.items))
	for i, c := range candidates.items {
		candidateIDs[i] = c.ID
	}
	span.SetAttributes(
		attribute.String(telemetry.AttrObsInput, jsonIDs(candidateIDs)),
		telemetry.TraceMetadata("candidate_count").Int(candidates.total),
		telemetry.TraceMetadata("floor_pass_count").Int(candidates.floorPass),
		telemetry.TraceMetadata("story_count").Int(countStories(pooled)),
		telemetry.TraceMetadata("headline_count").Int(len(headlines)),
		telemetry.TraceMetadata("window_since").String(pool.Since.Format(time.RFC3339)),
		telemetry.TraceMetadata("window_until").String(pool.Until.Format(time.RFC3339)),
	)
	slog.Info("digest: candidates prepared", "component", "digestartifact", "date", dateStr,
		"since", pool.Since, "until", pool.Until,
		"pool", len(pool.Articles), "stories", countStories(pooled), "headlines", len(headlines),
		"unique", candidates.total, "floor_pass", candidates.floorPass, "selected", len(candidates.items))
	artifact := Artifact{ID: day.Format("20060102"), Date: day, CandidateCount: candidates.total + len(headlines), FloorPassCount: candidates.floorPass, Subject: "Your Daily Digest - " + day.Format("January 2, 2006"), WindowStart: pool.Since, WindowEnd: pool.Until}
	seenOn := map[string]time.Time{}
	for _, c := range pool.Stories {
		if !c.SeenOn.IsZero() {
			seenOn[c.ID] = c.SeenOn
		}
	}
	for _, h := range headlines {
		item := s.item(day, Candidate{Article: h}, seenOn)
		// "Qualifies for For you" is the Score floor: the select call never
		// judged a Headline, so the floor is the only taste test it had.
		item.Section, item.MatchesInterests = SectionHeadlines, h.Score >= s.floor
		artifact.Items = append(artifact.Items, item)
	}
	if len(candidates.items) > 0 {
		slog.Info("digest: calling frontier select", "component", "digestartifact", "date", dateStr, "candidates", len(candidates.items))
		start := time.Now()
		choices, err := s.frontier.Select(ctx, candidates.items)
		if err != nil {
			return Artifact{}, false, fmt.Errorf("frontier select, after %s: %w", time.Since(start).Round(time.Millisecond), err)
		}
		slog.Info("digest: frontier select returned", "component", "digestartifact", "date", dateStr, "elapsed", time.Since(start).String(), "choices", len(choices))
		byID := make(map[string]Choice, len(choices))
		for _, choice := range choices {
			byID[choice.ArticleID] = choice
		}
		for _, candidate := range candidates.items {
			if _, ok := byID[candidate.ID]; ok {
				item := s.item(day, candidate, seenOn)
				item.Section = SectionForYou
				artifact.Items = append(artifact.Items, item)
			}
		}
	}
	artifact.SelectedCount = len(artifact.Items)
	if artifact.SelectedCount == 0 {
		// Still returned so n8n sends it (#79's AC12), but not persisted: the
		// endpoint is idempotent, and a saved empty artifact would be re-sent
		// for this date even after the pipeline recovers. Not persisting also
		// keeps the next window anchored to the last Digest that had Articles.
		artifact.EmptyReason = emptyReason(artifact)
		artifact.HTML, artifact.Text = Render(artifact)
		slog.Warn("digest: empty, not persisted", "component", "digestartifact", "date", dateStr, "reason", artifact.EmptyReason)
		return artifact, false, nil
	}
	if err := s.writeUps(ctx, span, day, pool, artifact.Items); err != nil {
		return Artifact{}, false, err
	}
	artifact.Weekend = s.weekend(ctx, day)
	artifact.HTML, artifact.Text = Render(artifact)
	saved, created, err := s.store.Save(ctx, artifact)
	if err == nil && created {
		s.scoreSelected(ctx, candidates.items, artifact)
	}
	return saved, created, err
}

// writeUps gives every Story in the window its Write-up, the Digest's
// Stories first so a spent budget costs the Stories nobody was sent, and
// sets each Digest Story's lede. Write-ups are written only for a Digest
// that will be saved: an empty Digest is no Edition.
func (s *Service) writeUps(ctx context.Context, span trace.Span, day time.Time, pool Pool, items []Item) error {
	if s.writer == nil {
		return nil
	}
	minCoverage := pool.MinCoverage
	if minCoverage <= 0 {
		minCoverage = stories.DefaultMinCoverage
	}
	byID := map[string]WindowStory{}
	var rest []WindowStory
	for _, c := range pool.Stories {
		if stories.IsStory(c.Members, minCoverage) {
			byID[c.ID] = c
			rest = append(rest, c)
		}
	}
	var ordered []WindowStory
	inDigest := map[string]bool{}
	for _, item := range items {
		if c, ok := byID[item.ID]; ok && item.IsStory() && !inDigest[item.ID] {
			inDigest[item.ID] = true
			ordered = append(ordered, c)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool {
		a, b := stories.Score(rest[i].Members), stories.Score(rest[j].Members)
		if a != b {
			return a > b
		}
		return rest[i].ID < rest[j].ID
	})
	for _, c := range rest {
		if !inDigest[c.ID] {
			ordered = append(ordered, c)
		}
	}
	if len(ordered) == 0 {
		return nil
	}
	written, err := s.writer.WriteUps(ctx, day, ordered)
	if err != nil {
		return fmt.Errorf("write-ups: %w", err)
	}
	for i := range items {
		if !items[i].IsStory() {
			continue
		}
		w := written[items[i].ID]
		items[i].Lede = w.Lede
		if u := w.UpdateTo; u != nil {
			items[i].UpdateURL = s.baseURL + EditionStoryPath(u.Date, u.StoryID)
		}
	}
	span.SetAttributes(
		telemetry.TraceMetadata("writeup_stories").Int(len(ordered)),
		telemetry.TraceMetadata("writeup_missing").Int(len(ordered)-len(written)),
	)
	return nil
}

// scoreSelected marks every candidate's Article trace with whether the saved
// Digest chose it. The Digest date is the timestamp: it is fixed per Digest,
// so a re-emitted score overwrites rather than adds (internal/telemetry).
func (s *Service) scoreSelected(ctx context.Context, candidates []Candidate, digest Artifact) {
	chosen := make(map[string]bool, len(digest.Items))
	for _, item := range digest.Items {
		chosen[item.ID] = true
	}
	for _, c := range candidates {
		if c.IsStory() {
			continue // a Story has no trace of its own
		}
		score := telemetry.BooleanScore(telemetry.ArticleIndexKey(c.ID), SelectedScore, chosen[c.ID], digest.Date)
		telemetry.EmitScore(ctx, s.scores, score)
	}
}

func jsonIDs(ids []string) string {
	data, _ := json.Marshal(ids)
	return string(data)
}

type prepared struct {
	items            []Candidate
	total, floorPass int
}

func uniqueAndDiverse(articles []Article, floor, max int) prepared {
	seen := map[string]bool{}
	unique := make([]Article, 0, len(articles))
	for _, a := range articles {
		key := a.CanonicalURL
		if a.IsStory() {
			key = "story:" + a.ID
		}
		if key != "" && !seen[key] {
			seen[key] = true
			unique = append(unique, a)
		}
	}
	sort.SliceStable(unique, func(i, j int) bool { return unique[i].Score > unique[j].Score })
	passing, rejected := []Article{}, []Article{}
	for _, a := range unique {
		if a.Score >= floor {
			passing = append(passing, a)
		} else {
			rejected = append(rejected, a)
		}
	}
	selected := diverse(passing, max)
	// Tops up to three even when nothing passes: low-scoring candidates must
	// never force an empty Digest (#79's AC12).
	if len(selected) < 3 {
		for _, a := range diverse(rejected, 3-len(selected)) {
			a.Exploration = true
			selected = append(selected, a)
		}
	}
	return prepared{items: selected, total: len(unique), floorPass: len(passing)}
}

// diverse greedily applies a small repeat penalty. It biases source/topic
// variety but never imposes quotas or excludes a high-scoring Article.
func diverse(articles []Article, limit int) []Candidate {
	remaining := append([]Article(nil), articles...)
	out := []Candidate{}
	sources, topics := map[string]int{}, map[string]int{}
	for len(remaining) > 0 && len(out) < limit {
		best := 0
		bestValue := -1 << 30
		for i, a := range remaining {
			value := a.Score*100 - sources[a.Source]*10
			for _, topic := range a.Topics {
				value -= topics[topic] * 5
			}
			if value > bestValue {
				best, bestValue = i, value
			}
		}
		a := remaining[best]
		remaining = append(remaining[:best], remaining[best+1:]...)
		out = append(out, Candidate{Article: a})
		sources[a.Source]++
		for _, topic := range a.Topics {
			topics[topic]++
		}
	}
	return out
}

// without is articles less the ones in drop, by id.
func without(articles, drop []Article) []Article {
	dropped := map[string]bool{}
	for _, a := range drop {
		dropped[a.ID] = true
	}
	var out []Article
	for _, a := range articles {
		if !dropped[a.ID] {
			out = append(out, a)
		}
	}
	return out
}

func countStories(articles []Article) int {
	n := 0
	for _, a := range articles {
		if a.IsStory() {
			n++
		}
	}
	return n
}

// withStories is the Digest pool: each Story as one candidate, ahead of
// the Articles that are not in one (#232's dedupe). A cluster short of the
// minimum Coverage is no Story, and its Articles stay candidates alone.
func withStories(pool Pool) []Article {
	minCoverage := pool.MinCoverage
	if minCoverage <= 0 {
		minCoverage = stories.DefaultMinCoverage
	}
	candidates := storyCandidates(pool.Stories, minCoverage)
	inStory := map[string]bool{}
	for _, c := range pool.Stories {
		if stories.IsStory(c.Members, minCoverage) {
			for _, m := range c.Members {
				inStory[m.ArticleID] = true
			}
		}
	}
	for _, a := range pool.Articles {
		if !inStory[a.ID] {
			candidates = append(candidates, a)
		}
	}
	return candidates
}

// storyCandidates turns the window's Stories with enough Coverage into candidates. The
// headline Article lends its title and Summary until Write-ups exist. Each
// Story is its own diversity key, so Stories never penalise each other.
func storyCandidates(window []WindowStory, minCoverage int) []Article {
	var out []Article
	for _, c := range window {
		if !stories.IsStory(c.Members, minCoverage) {
			continue
		}
		headline := stories.Headline(c.Members)
		var topics []string
		if tag := stories.Tag(c.Members); tag != "" {
			topics = []string{tag}
		}
		out = append(out, Article{
			ID: c.ID, Kind: KindStory, Title: headline.Title, Summary: headline.Summary, Author: headline.Author,
			Source: "story:" + c.ID, Score: stories.Score(c.Members), Topics: topics,
			Coverage: stories.Coverage(c.Members), Sources: stories.SourceTitles(c.Members),
			Skipped: stories.Skipped(c.Members),
		})
	}
	return out
}

// item links the Article to its PWA page, which records the Open (#252) and
// takes the Vote. Old Digests' /r/{id} and GET vote links keep working.
// seenOn dates the Stories an earlier Digest showed.
func (s *Service) item(day time.Time, c Candidate, seenOn map[string]time.Time) Item {
	if c.IsStory() {
		// The Edition's Story page, so a link opens the Write-up this
		// Digest quoted, never a later one (#256).
		page := s.baseURL + EditionStoryPath(day, c.ID)
		item := Item{Candidate: c, ReadURL: page}
		if seen, ok := seenOn[c.ID]; ok {
			item.SeenOn, item.SeenURL = &seen, s.baseURL+EditionStoryPath(seen, c.ID)
		}
		return item
	}
	return Item{Candidate: c, ReadURL: s.baseURL + "/articles/" + c.ID}
}

// EditionStoryPath is the path of a Story's page in the Edition of day.
func EditionStoryPath(day time.Time, storyID string) string {
	return "/e/" + day.Format("2006-01-02") + "/s/" + storyID
}

// EditionItemPath is an item's place on the Edition page of day: its
// anchor (#item-{id}) in the All tab.
func EditionItemPath(day time.Time, itemID string) string {
	return "/e/" + day.Format("2006-01-02") + "#" + ItemAnchor(itemID)
}

// ItemAnchor is an item's element id on its Edition page.
func ItemAnchor(itemID string) string { return "item-" + itemID }

func emptyReason(a Artifact) string {
	if a.CandidateCount == 0 {
		// The window is on the database clock (TIMESTAMP columns), so no zone
		// is claimed here.
		return fmt.Sprintf("No Articles finished Enrichment between %s and %s.", a.WindowStart.Format("Jan 2 15:04"), a.WindowEnd.Format("Jan 2 15:04"))
	}
	return fmt.Sprintf("The selection model chose none of %d candidate Articles.", a.CandidateCount)
}
func date(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
