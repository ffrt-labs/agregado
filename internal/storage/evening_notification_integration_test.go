//go:build integration

package storage

import (
	"context"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

func TestTheEveningNotificationSettingsReadBackOrAreTheDefaults(t *testing.T) {
	ctx := context.Background()
	db := migratedDB(t)
	repo := NewSettingsRepo(db)
	want := func(want eveningset.NotificationSettings) {
		t.Helper()
		got, err := repo.EveningNotification(ctx)
		if err != nil || got.At != want.At || got.On != want.On || !got.Since.Equal(want.Since) {
			t.Errorf("settings = %+v, %v; want %+v", got, err, want)
		}
	}
	want(eveningset.DefaultNotificationSettings)
	for _, s := range []eveningset.NotificationSettings{
		{At: eveningset.TimeOfDay{Hour: 12, Minute: 30}},
		{At: eveningset.TimeOfDay{Hour: 16, Minute: 5}, On: true, Since: time.Date(2026, 12, 29, 20, 0, 0, 123456789, time.UTC)},
	} {
		if err := repo.SetEveningNotification(ctx, s); err != nil {
			t.Fatal(err)
		}
		want(s)
	}
	// A value that is no setting of ours must not stop the page.
	for _, bad := range []string{`{"at":"21:00","on":true}`, `{"at":"soon","on":true}`, `"21:00"`} {
		exec(t, db, `UPDATE settings SET value = '`+bad+`' WHERE key = 'evening_notification'`)
		want(eveningset.DefaultNotificationSettings)
	}
}
