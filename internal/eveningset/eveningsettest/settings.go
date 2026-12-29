package eveningsettest

import (
	"context"
	"sync"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

// Settings is an eveningset.NotificationSettingsStore in memory. The zero
// value has the defaults.
type Settings struct {
	mu    sync.Mutex
	saved *eveningset.NotificationSettings
}

var _ eveningset.NotificationSettingsStore = (*Settings)(nil)

func (s *Settings) EveningNotification(context.Context) (eveningset.NotificationSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.saved == nil {
		return eveningset.DefaultNotificationSettings, nil
	}
	return *s.saved, nil
}

func (s *Settings) SetEveningNotification(_ context.Context, to eveningset.NotificationSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = &to
	return nil
}
