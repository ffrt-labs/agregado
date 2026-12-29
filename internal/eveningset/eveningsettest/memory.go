package eveningsettest

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

// Memory is an eveningset.Store in memory. The zero value is empty.
type Memory struct {
	mu       sync.Mutex
	launch   time.Time
	sets     []eveningset.Set
	archived map[key]bool
	matches  map[string]map[string]int64
	calls    map[time.Time]int
}

type key struct {
	evening  time.Time
	position int
}

var _ eveningset.Store = (*Memory)(nil)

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

func (m *Memory) Act(_ context.Context, evening time.Time, position int, action eveningset.Action, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := m.find(evening)
	if set == nil || position < 1 || position > len(set.Items) {
		return eveningset.ErrNoItem
	}
	item := &set.Items[position-1]
	switch {
	case action == eveningset.OpenOriginal && item.OriginalOpenedAt == nil:
		item.OriginalOpenedAt = &at
	case action == eveningset.Skip && !item.Acted():
		item.SkippedAt = &at
	case action == eveningset.Done && item.DoneAt == nil:
		for i := range m.sets {
			for j := range m.sets[i].Items {
				same := &m.sets[i].Items[j]
				if same.Kind == item.Kind && same.Ref == item.Ref && !m.sets[i].Evening.Before(evening) && same.DoneAt == nil {
					same.DoneAt, same.SkippedAt = &at, nil
				}
			}
		}
	}
	return nil
}

func (m *Memory) ToArchive(context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := map[string]bool{}
	m.done(func(k key, item eveningset.Item) {
		if !m.archived[k] {
			ids[item.Ref] = true
		}
	})
	return slices.Sorted(maps.Keys(ids)), nil
}

func (m *Memory) Archived(_ context.Context, id string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.archived == nil {
		m.archived = map[key]bool{}
	}
	m.done(func(k key, item eveningset.Item) {
		if item.Ref == id {
			m.archived[k] = true
		}
	})
	return nil
}

// done calls f on every Bookmark that is Done.
func (m *Memory) done(f func(key, eveningset.Item)) {
	for _, set := range m.sets {
		for _, item := range set.Items {
			if item.Kind == eveningset.Bookmark && item.DoneAt != nil {
				f(key{set.Evening, item.Position}, item)
			}
		}
	}
}

func (m *Memory) Skips(context.Context) (map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	skips := map[string]int{}
	for _, set := range m.sets {
		for _, item := range set.Items {
			if item.Kind == eveningset.Bookmark && item.SkippedAt != nil {
				skips[item.Ref]++
			}
		}
	}
	return skips, nil
}

func (m *Memory) Matches(_ context.Context, version string) (map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.matches[version]), nil
}

func (m *Memory) SaveMatch(_ context.Context, version, bookmarkID string, goalID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.matches == nil {
		m.matches = map[string]map[string]int64{}
	}
	if m.matches[version] == nil {
		m.matches[version] = map[string]int64{}
	}
	m.matches[version][bookmarkID] = goalID
	return nil
}

func (m *Memory) TakeMatchCall(_ context.Context, day time.Time, limit int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calls[day] >= limit {
		return false, nil
	}
	if m.calls == nil {
		m.calls = map[time.Time]int{}
	}
	m.calls[day]++
	return true, nil
}
