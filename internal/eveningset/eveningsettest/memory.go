package eveningsettest

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

// Memory is a Store in memory. The zero value is empty.
type Memory struct {
	mu       sync.Mutex
	launch   time.Time
	sets     []eveningset.Set
	archived map[eveningset.ItemID]bool
	matches  map[string]map[string]eveningset.Match
	calls    map[time.Time]int
	notified map[time.Time]notification
	seen     map[string]map[string]time.Time
	expired  map[string]time.Time
}

// notification is one evening's, claimed. sent is zero until confirmed.
type notification struct {
	sent     time.Time
	reminded bool
}

var _ Store = (*Memory)(nil)

func (m *Memory) Launch(_ context.Context, at time.Time) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.launch.IsZero() {
		m.launch = at
	}
	return m.launch, nil
}

func (m *Memory) find(evening time.Time) *eveningset.Set {
	for i := range m.sets {
		if m.sets[i].Evening.Equal(evening) {
			return &m.sets[i]
		}
	}
	return nil
}

func (m *Memory) Set(_ context.Context, evening time.Time) (eveningset.Set, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := m.find(evening)
	if set == nil {
		return eveningset.Set{}, false, nil
	}
	out := *set
	out.Items = slices.Clone(set.Items)
	return out, true, nil
}

func (m *Memory) Save(_ context.Context, set eveningset.Set) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.find(set.Evening) == nil {
		set.Items = slices.Clone(set.Items)
		m.sets = append(m.sets, set)
	}
	return nil
}

func (m *Memory) Opened(_ context.Context, evening, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if set := m.find(evening); set != nil && set.OpenedAt == nil {
		set.OpenedAt = &at
	}
	return nil
}

func (m *Memory) Act(_ context.Context, id eveningset.ItemID, action eveningset.Action, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := m.find(id.Evening)
	if set == nil || id.Position < 1 || id.Position > len(set.Items) {
		return eveningset.ErrNoItem
	}
	item := &set.Items[id.Position-1]
	switch {
	case action == eveningset.OpenOriginal && item.OriginalOpenedAt == nil:
		item.OriginalOpenedAt = &at
	case action == eveningset.Skip && !item.Acted():
		item.SkippedAt = &at
	case action == eveningset.Done && item.DoneAt == nil:
		for i := range m.sets {
			if m.savedAgain(item.Ref, set.BuiltAt, m.sets[i].BuiltAt) {
				continue
			}
			for j := range m.sets[i].Items {
				same := &m.sets[i].Items[j]
				if same.Kind == item.Kind && same.Ref == item.Ref && !m.sets[i].Evening.Before(id.Evening) && same.DoneAt == nil {
					same.DoneAt, same.SkippedAt = &at, nil
				}
			}
		}
	}
	return nil
}

// savedAgain says whether a marker was first seen after one set was built and
// by the time another was.
func (m *Memory) savedAgain(ref string, after, by time.Time) bool {
	for marker, at := range m.seen[ref] {
		if marker != "" && at.After(after) && !at.After(by) {
			return true
		}
	}
	return false
}

func (m *Memory) Takeaway(_ context.Context, id eveningset.ItemID, text string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := m.find(id.Evening)
	if set == nil || id.Position < 1 || id.Position > len(set.Items) || !set.Items[id.Position-1].AsksTakeaway() {
		return eveningset.ErrNoItem
	}
	set.Items[id.Position-1].Takeaway = text
	return nil
}

func (m *Memory) Record(context.Context) (eveningset.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	record := eveningset.Record{Launch: m.launch}
	for evening, n := range m.notified {
		if !n.sent.IsZero() && (record.Start.IsZero() || evening.Before(record.Start)) {
			record.Start = evening
		}
	}
	for _, set := range m.sets {
		if set.OpenedAt != nil {
			record.Opened = append(record.Opened, set.Evening)
		}
		for _, item := range slices.Backward(set.Items) {
			if item.Takeaway != "" {
				record.Takeaways = append(record.Takeaways, eveningset.Written{Evening: set.Evening, Goal: item.Goal, Title: item.Title, URL: item.URL, Text: item.Takeaway})
			}
		}
	}
	slices.SortFunc(record.Opened, time.Time.Compare)
	slices.SortStableFunc(record.Takeaways, func(a, b eveningset.Written) int { return b.Evening.Compare(a.Evening) })
	return record, nil
}

func (m *Memory) ToArchive(context.Context) (map[string]time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	done := map[string]time.Time{}
	m.done(func(k eveningset.ItemID, item eveningset.Item) {
		if built := m.find(k.Evening).BuiltAt; !m.archived[k] && !built.Before(done[item.Ref]) {
			done[item.Ref] = built
		}
	})
	return done, nil
}

func (m *Memory) Archived(_ context.Context, id string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.archived == nil {
		m.archived = map[eveningset.ItemID]bool{}
	}
	m.done(func(k eveningset.ItemID, item eveningset.Item) {
		if item.Ref == id {
			m.archived[k] = true
		}
	})
	return nil
}

// done calls f on every Bookmark that is Done.
func (m *Memory) done(f func(eveningset.ItemID, eveningset.Item)) {
	for _, set := range m.sets {
		for _, item := range set.Items {
			if item.Kind == eveningset.Bookmark && item.DoneAt != nil {
				f(eveningset.ItemID{Evening: set.Evening, Position: item.Position}, item)
			}
		}
	}
}

func (m *Memory) Saw(_ context.Context, markers map[string][]string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil {
		m.seen = map[string]map[string]time.Time{}
	}
	for id, all := range markers {
		if m.seen[id] == nil {
			m.seen[id] = map[string]time.Time{}
		}
		for _, marker := range append([]string{""}, all...) {
			if _, known := m.seen[id][marker]; !known {
				m.seen[id][marker] = at
			}
		}
	}
	return nil
}

func (m *Memory) Expire(_ context.Context, ids []string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.expired == nil {
		m.expired = map[string]time.Time{}
	}
	for _, id := range ids {
		m.expired[id] = at
	}
	return nil
}

func (m *Memory) Pasts(context.Context) (map[string]eveningset.Past, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pasts := map[string]eveningset.Past{}
	for id, seen := range m.seen {
		past := pasts[id]
		past.Seen = maps.Clone(seen)
		pasts[id] = past
	}
	for id, at := range m.expired {
		past := pasts[id]
		past.ExpiredAt = &at
		pasts[id] = past
	}
	for _, set := range m.sets {
		for _, item := range set.Items {
			if item.Kind != eveningset.Bookmark {
				continue
			}
			past := pasts[item.Ref]
			if item.SkippedAt != nil {
				past.Skipped = append(past.Skipped, set.Evening)
			}
			if item.BroughtBack && set.OpenedAt != nil {
				past.BroughtBackBy = append(past.BroughtBackBy, item.GoalID)
			}
			pasts[item.Ref] = past
		}
	}
	return pasts, nil
}

func (m *Memory) DiscoveryTrial(context.Context) (eveningset.DiscoveryTrial, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var trial eveningset.DiscoveryTrial
	for _, set := range m.sets {
		for _, item := range set.Items {
			if item.Kind != eveningset.Discovery || set.OpenedAt == nil {
				continue
			}
			tally := &trial.Surprise
			if item.GoalID != 0 {
				tally = &trial.Fitting
			}
			tally.Shown++
			if item.OriginalOpenedAt != nil {
				tally.Opened++
			}
		}
	}
	return trial, nil
}

func (m *Memory) Matches(_ context.Context, version string) (map[string]eveningset.Match, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.matches[version]), nil
}

func (m *Memory) MatchCalls(_ context.Context, at time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[eveningset.MatchDay(at)], nil
}

func (m *Memory) ClaimMatch(_ context.Context, version, bookmarkID string, at, until time.Time, limit int) (eveningset.Claim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	match, asked := m.matches[version][bookmarkID]
	if asked && (match.Answered() || at.Before(match.RetryAt)) {
		return eveningset.Taken, nil
	}
	day := eveningset.MatchDay(at)
	if m.calls[day] >= limit {
		return eveningset.NoneLeft, nil
	}
	if m.calls == nil {
		m.calls = map[time.Time]int{}
	}
	m.calls[day]++
	match.At, match.RetryAt = at, until
	m.putMatch(version, bookmarkID, match)
	return eveningset.Claimed, nil
}

func (m *Memory) SaveMatch(_ context.Context, version, bookmarkID string, goalID int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.putMatch(version, bookmarkID, eveningset.Match{GoalID: goalID, At: at, Failures: m.matches[version][bookmarkID].Failures})
	return nil
}

func (m *Memory) RetryMatch(_ context.Context, version, bookmarkID string, failures int, at, retryAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if match, asked := m.matches[version][bookmarkID]; !asked || !match.Answered() {
		m.putMatch(version, bookmarkID, eveningset.Match{At: at, RetryAt: retryAt, Failures: failures})
	}
	return nil
}

func (m *Memory) putMatch(version, bookmarkID string, match eveningset.Match) {
	if m.matches == nil {
		m.matches = map[string]map[string]eveningset.Match{}
	}
	if m.matches[version] == nil {
		m.matches[version] = map[string]eveningset.Match{}
	}
	m.matches[version][bookmarkID] = match
}

func (m *Memory) ClaimNotification(_ context.Context, evening, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, taken := m.notified[evening]; taken || m.find(evening) == nil {
		return false, nil
	}
	if m.notified == nil {
		m.notified = map[time.Time]notification{}
	}
	m.notified[evening] = notification{}
	return true, nil
}

func (m *Memory) ClaimReminder(_ context.Context, evening, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.notified[evening]
	if n.reminded || m.find(evening) == nil {
		return false, nil
	}
	if m.notified == nil {
		m.notified = map[time.Time]notification{}
	}
	n.reminded = true
	m.notified[evening] = n
	return true, nil
}

func (m *Memory) NotificationSent(_ context.Context, evening, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, claimed := m.notified[evening]
	if !claimed {
		return eveningset.ErrNotClaimed
	}
	if n.sent.IsZero() {
		n.sent = at
		m.notified[evening] = n
	}
	return nil
}

func (m *Memory) IgnoredInARow(_ context.Context, since, before time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	evenings := slices.SortedFunc(maps.Keys(m.notified), time.Time.Compare)
	ignored := 0
	for _, evening := range evenings {
		n, set := m.notified[evening], m.find(evening)
		if n.sent.IsZero() || n.sent.Before(since) || !evening.Before(before) {
			continue
		}
		ignored++
		if set.Used() {
			ignored = 0
		}
	}
	return ignored, nil
}
