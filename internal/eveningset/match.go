package eveningset

import (
	"cmp"
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/karakeep"
)

const (
	// MaxMatchCallsPerDay is matching's share of Workers AI's free 10,000
	// neurons a day, which the Digest needs first. A call cost about 3.6 on
	// the default model when first measured in production, so this is some 4% of
	// them. A call that failed counts.
	MaxMatchCallsPerDay = 120
	// KeptForNew is how many of them Expired Bookmarks cannot have. There can be
	// hundreds of those, and the day's calls would be gone soon after midnight,
	// before what is saved that day for the evening.
	KeptForNew = 5
	// MatchesPerPoll is how many calls each of n8n's polls makes, one after the
	// other. With one every 5 minutes, a day's calls take about an hour.
	MatchesPerPoll = 3
	// MaxExtract is how much of a Bookmark's text a call reads, in bytes.
	MaxExtract = 600

	// matchesPerBuild is how many a build makes, all at once: as many as it
	// could offer. The rest was matched during the day.
	matchesPerBuild = MaxItems
	// defaultMatchBudget is how long a build waits for those.
	defaultMatchBudget = 10 * time.Second

	// outageFailures of different Bookmarks in a row mean that the model is
	// down or out of quota, not that they are at fault. Nobody then asks for
	// outageRest: the calls would be gone in an hour, for nothing.
	outageFailures = 3
	outageRest     = time.Hour
	// A Bookmark that failed waits firstRetry, then retryGrowth times as long
	// after each failure, up to lastRetry.
	firstRetry  = time.Hour
	retryGrowth = 4
	lastRetry   = 7 * 24 * time.Hour

	// callLimit ends a call that hangs. It is well past what internal/ai allows
	// one, so that no call is cut off that would still be answered.
	callLimit = 10 * time.Minute
	// claimFor is for how long nobody else asks about the same Bookmark: longer
	// than a whole poll can take.
	claimFor = 45 * time.Minute
)

// Matcher asks a cheap model which of the active Goals a Bookmark serves, 0
// for none. extract is a few lines of its text, or "".
type Matcher interface {
	MatchGoal(ctx context.Context, title, extract string, active goals.List) (int64, error)
}

// question is a Bookmark to ask about.
type question struct {
	bookmark karakeep.Bookmark
	// expired: only a Goal can bring it back.
	expired bool
	// before is what came of asking about it before.
	before Match
}

// limit is how many calls the day can have had before this one.
func (q question) limit() int {
	if q.expired {
		return MaxMatchCallsPerDay - KeptForNew
	}
	return MaxMatchCallsPerDay
}

// suspect says that it failed in what looked like an outage (asking.fail), so
// it is not known whether it was at fault.
func (q question) suspect() bool {
	return !q.before.At.IsZero() && !q.before.Answered() && !q.before.RetryAt.After(q.before.At)
}

// questions are the Bookmarks without an answer that can be asked about now, in
// the order to ask: those that can be offered whatever the answer, then the
// Expired ones that a Goal could bring back, each in the order given. Last are
// those that failed in what looked like an outage, until the model has answered
// another: whether they or the model are at fault, they hold nobody up.
func questions(pile []karakeep.Bookmark, matches map[string]Match, pasts map[string]Past, active goals.List, launch, now time.Time) []question {
	answered := lastAnswer(matches)
	var first, expired, suspects []question
	for _, b := range pile {
		q := question{bookmark: b, before: matches[b.ID]}
		if m, asked := matches[b.ID]; asked && (m.Answered() || now.Before(m.RetryAt)) {
			continue
		}
		past, group := pasts[b.ID], &first
		if since, isExpired := past.expired(candidate{Bookmark: b, GoalUnknown: true}, launch, now); isExpired {
			if !past.canComeBack(b, active, launch, since) {
				continue
			}
			q.expired, group = true, &expired
		}
		if q.suspect() && !answered.After(q.before.At) {
			group = &suspects
		}
		*group = append(*group, q)
	}
	return append(append(first, expired...), suspects...)
}

// MatchMore asks about a few Bookmarks that have no answer yet, MatchesPerPoll
// at most, and does not wait for it: the model can be slow. While the last ones
// it asked about are not answered it does nothing. It is what n8n's polls do all
// day, so that a set finds its answers there.
func (s *Service) MatchMore(ctx context.Context, now time.Time) {
	if !s.polling.TryLock() {
		return
	}
	ctx = context.WithoutCancel(ctx)
	s.background.Go(func() {
		defer evidence.ExitOnPanic(ctx)
		defer s.polling.Unlock()
		if err := s.matchMore(ctx, now); err != nil {
			warn(ctx, "matching Bookmarks to the Goals failed, will try again", err)
		}
	})
}

// Wait waits for the calls that are still to be answered, or until ctx ends.
func (s *Service) Wait(ctx context.Context) { s.background.wait(ctx) }

// running are goroutines that can be waited for at any time, up to a deadline,
// which a sync.WaitGroup does not allow while more are started.
type running struct {
	mu   sync.Mutex
	n    int
	idle chan struct{} // closed when n is 0 again
}

func (r *running) Go(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.n == 0 {
		r.idle = make(chan struct{})
	}
	r.n++
	go func() {
		defer func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.n--; r.n == 0 {
				close(r.idle)
			}
		}()
		f()
	}()
}

func (r *running) wait(ctx context.Context) {
	r.mu.Lock()
	n, idle := r.n, r.idle
	r.mu.Unlock()
	if n == 0 {
		return
	}
	select {
	case <-idle:
	case <-ctx.Done():
	}
}

func (s *Service) matchMore(ctx context.Context, now time.Time) error {
	if s.Bookmarks == nil || s.Matcher == nil || s.resting(now) {
		return nil
	}
	list, err := s.Goals.Goals(ctx)
	if err != nil {
		return err
	}
	active := list.Active()
	if len(active) == 0 {
		return nil
	}
	// Most polls end here, once the day's calls are made.
	calls, err := s.Store.MatchCalls(ctx, now)
	if err != nil || calls >= MaxMatchCallsPerDay {
		return err
	}
	pile, err := s.pile(ctx)
	if err != nil {
		return err
	}
	done, err := s.Store.ToArchive(ctx)
	if err != nil {
		return err
	}
	pile = without(pile, done)
	record, err := s.Store.Record(ctx)
	if err != nil {
		return err
	}
	// Before the first set, what would be so if it were now.
	launch := record.Launch
	if launch.IsZero() {
		launch = now
	}
	pasts, err := s.Store.Pasts(ctx)
	if err != nil {
		return err
	}
	for _, b := range pile {
		pasts[b.ID] = pasts[b.ID].see(b, now)
	}
	matches, err := s.Store.Matches(ctx, list.Version())
	if err != nil {
		return err
	}
	a := s.newAsking(active, list.Version(), matches, calls, now)
	for _, q := range questions(pile, matches, pasts, active, launch, now) {
		if a.calls == MatchesPerPoll || a.stopped() {
			break
		}
		a.ask(ctx, q)
	}
	a.end(ctx)
	return nil
}

// matchForBuild asks about the few Bookmarks tonight's set could offer that have
// no answer yet, and waits a little for the answers. One that comes later is
// kept for another evening.
func (s *Service) matchForBuild(ctx context.Context, unasked []question, active goals.List, version string, matches map[string]Match, now time.Time) error {
	if s.resting(now) || len(unasked) == 0 {
		return nil
	}
	calls, err := s.Store.MatchCalls(ctx, now)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	a := s.newAsking(active, version, matches, calls, now)
	done := make(chan struct{})
	s.background.Go(func() {
		defer evidence.ExitOnPanic(ctx)
		defer close(done)
		var wg sync.WaitGroup
		for _, q := range unasked[:min(len(unasked), matchesPerBuild)] {
			wg.Go(func() {
				defer evidence.ExitOnPanic(ctx)
				a.ask(ctx, q)
			})
		}
		wg.Wait()
		a.end(ctx)
	})
	budget := time.NewTimer(s.MatchBudget)
	defer budget.Stop()
	select {
	case <-done:
	case <-budget.C:
	}
	return nil
}

// asking is one round of calls, and what their failures say.
type asking struct {
	s       *Service
	active  goals.List
	version string
	now     time.Time

	mu sync.Mutex
	// calls is how many it made, used how many the day has had at least.
	calls, used int
	// answered is when the model last gave an answer.
	answered time.Time
	// down: the last round ended in an outage and nobody was answered since,
	// so one more failure is enough to see that it lasts.
	down bool
	// failed are those that failed since, in a row: theirs or an outage's.
	failed []question
	// over: the model is down, or the database.
	over bool
}

func (s *Service) newAsking(active goals.List, version string, matches map[string]Match, used int, now time.Time) *asking {
	a := &asking{s: s, active: active, version: version, used: used, now: now, answered: lastAnswer(matches)}
	for _, m := range matches {
		a.down = a.down || (question{before: m}).suspect() && m.At.After(a.answered)
	}
	return a
}

// lastAnswer is when the model last gave one, zero if never.
func lastAnswer(matches map[string]Match) time.Time {
	var last time.Time
	for _, m := range matches {
		if m.Answered() && m.At.After(last) {
			last = m.At
		}
	}
	return last
}

func (a *asking) stopped() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.over
}

// ask makes one call, if it may, and keeps what came of it. Nothing stops a
// call that was made: it is paid for.
func (a *asking) ask(ctx context.Context, q question) {
	a.mu.Lock()
	full := a.over || a.used >= q.limit()
	a.mu.Unlock()
	if full {
		return
	}
	title, extract := a.s.subject(ctx, q.bookmark)
	if title == "" && extract == "" {
		a.retry(ctx, q, q.before.Failures+1) // not crawled yet, or never will be
		return
	}
	claim, err := a.s.Store.ClaimMatch(ctx, a.version, q.bookmark.ID, a.now, a.now.Add(claimFor), q.limit())
	a.mu.Lock()
	switch {
	case err != nil:
		a.over = true
	case claim == Claimed:
		a.calls++
	case claim == NoneLeft:
		a.used = max(a.used, q.limit())
	}
	a.mu.Unlock()
	if err != nil {
		warn(ctx, "counting a matching call failed", err)
		return
	}
	if claim != Claimed {
		return
	}
	calling, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	goal, err := a.s.Matcher.MatchGoal(calling, title, extract, a.active)
	if err != nil {
		warn(ctx, "matching a Bookmark to the Goals failed", err)
		a.fail(ctx, q)
		return
	}
	if err := a.s.Store.SaveMatch(ctx, a.version, q.bookmark.ID, goal, a.now); err != nil {
		warn(ctx, "storing a match failed", err)
		return
	}
	a.answer(ctx)
}

// answer: the model works, so those that failed before are at fault.
func (a *asking) answer(ctx context.Context) {
	a.mu.Lock()
	failed := a.failed
	a.failed, a.answered, a.down = nil, a.now, false
	a.mu.Unlock()
	a.blame(ctx, failed)
}

func (a *asking) fail(ctx context.Context, q question) {
	a.mu.Lock()
	if q.before.Failures > 0 || q.suspect() && a.answered.After(q.before.At) {
		// It failed before, when the model answered others, or others were
		// answered since: that it fails again says nothing about the model.
		a.mu.Unlock()
		a.blame(ctx, []question{q})
		return
	}
	a.failed = append(a.failed, q)
	outage := a.down || len(a.failed) >= outageFailures
	var failed []question
	if outage {
		a.over, failed, a.failed = true, a.failed, nil
	}
	a.mu.Unlock()
	if !outage {
		return
	}
	a.s.rest(a.now.Add(outageRest))
	for _, q := range failed {
		a.retry(ctx, q, q.before.Failures)
	}
}

// end settles the failures that were too few for an outage.
func (a *asking) end(ctx context.Context) {
	a.mu.Lock()
	failed, over := a.failed, a.over
	a.failed = nil
	a.mu.Unlock()
	if !over {
		a.blame(ctx, failed)
		return
	}
	for _, q := range failed { // a build's, that failed after the outage was seen
		a.retry(ctx, q, q.before.Failures)
	}
}

func (a *asking) blame(ctx context.Context, failed []question) {
	for _, q := range failed {
		a.retry(ctx, q, q.before.Failures+1)
	}
}

// retry keeps that q has no answer, and when to ask again. One that is not to
// blame can be asked as soon as anyone asks.
func (a *asking) retry(ctx context.Context, q question, failures int) {
	at := a.now
	if failures > q.before.Failures {
		at = at.Add(retryAfter(failures))
	}
	if err := a.s.Store.RetryMatch(ctx, a.version, q.bookmark.ID, failures, a.now, at); err != nil {
		warn(ctx, "storing a failed match failed", err)
	}
}

func retryAfter(failures int) time.Duration {
	wait := firstRetry
	for range failures - 1 {
		if wait *= retryGrowth; wait >= lastRetry {
			return lastRetry
		}
	}
	return wait
}

// resting says whether matching rests after an outage. It is kept in memory: a
// restart asks again, three times at most.
func (s *Service) resting(now time.Time) bool {
	s.restMu.Lock()
	defer s.restMu.Unlock()
	return now.Before(s.restUntil)
}

func (s *Service) rest(until time.Time) {
	s.restMu.Lock()
	defer s.restMu.Unlock()
	s.restUntil = until
}

// warn logs a failure by its kind. The text of err could repeat what was saved
// or what a model answered, or name Karakeep's host.
func warn(ctx context.Context, what string, err error) {
	code, cause := evidence.Kind(err)
	slog.WarnContext(ctx, "evening set: "+what, "component", "eveningset", "code", cmp.Or(code, "none"), "cause", string(cause))
}

// subject is what the model reads of a Bookmark: its title, and its page's
// description or else the start of its copy.
func (s *Service) subject(ctx context.Context, b karakeep.Bookmark) (title, extract string) {
	extract = strings.Join(strings.Fields(b.Description), " ")
	if extract == "" {
		if full, err := s.Bookmarks.Bookmark(ctx, b.ID); err == nil {
			extract = text(string(Readable(full.UntrustedHTML, "").HTML))
		}
	}
	if len(extract) > MaxExtract {
		extract = strings.ToValidUTF8(extract[:MaxExtract], "")
	}
	return strings.TrimSpace(b.Title), extract
}
