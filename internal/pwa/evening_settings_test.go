package pwa

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/eveningset/eveningsettest"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

// notificationPanel is the Evening tab's source.
func notificationPanel(t *testing.T, f *fixture) string {
	t.Helper()
	w := f.serve(get("/settings?tab=evening"))
	if w.Code != http.StatusOK {
		t.Fatalf("Settings = %d", w.Code)
	}
	_, panel, found := strings.Cut(w.Body.String(), `data-tab="evening">`+"\n")
	if !found {
		t.Fatalf("the Evening tab is not open:\n%s", w.Body)
	}
	panel, _, _ = strings.Cut(panel, "</section>")
	return panel
}

func withNotification(t *testing.T) (*fixture, *eveningsettest.Memory) {
	f, _, store := eveningFixture(t)
	f.notification = eveningset.NewNotifier(f.evening.(*eveningset.Service), store, &eveningsettest.Settings{}, "")
	return f, store
}

func TestSettingsChangeTheEveningNotification(t *testing.T) {
	f, _ := withNotification(t)
	inSource(t, notificationPanel(t, f), `name="on" value="1" checked`, `type="time" name="at"`, `value="21:00"`)

	save := func(form url.Values) {
		t.Helper()
		if w := f.serve(post("/settings/evening", form)); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/settings?tab=evening&done=evening" {
			t.Fatalf("save = %d to %q", w.Code, w.Header().Get("Location"))
		}
	}
	save(url.Values{"at": {"00:30"}, "on": {"1"}})
	inSource(t, notificationPanel(t, f), `value="1" checked`, `value="00:30"`)
	save(url.Values{"at": {"20:15"}})
	panel := notificationPanel(t, f)
	inSource(t, panel, `value="20:15"`)
	if strings.Contains(panel, "checked") || strings.Contains(panel, "turned itself off") {
		t.Errorf("turned off by hand:\n%s", panel)
	}

	w := f.serve(post("/settings/evening", url.Values{"at": {"03:45"}, "on": {"1"}}))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "03:30") {
		t.Errorf("a time too late = %d %s", w.Code, w.Body)
	}
	inSource(t, notificationPanel(t, f), `value="20:15"`)
}

func TestSettingsSayWhyTheNotificationTurnedItselfOff(t *testing.T) {
	f, store := withNotification(t)
	ctx := context.Background()
	for d := 20; d <= 26; d++ {
		evening := time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC)
		_ = store.Save(ctx, eveningset.Set{Evening: evening, Items: []eveningset.Item{{Position: 1, Kind: eveningset.Bookmark, Ref: "a"}}})
		_, _ = store.ClaimNotification(ctx, evening, evening)
		_ = store.NotificationSent(ctx, evening, evening)
	}
	panel := notificationPanel(t, f)
	inSource(t, panel, "turned itself off", "7 evenings in a row", `name="on" value="1">`)

	f.serve(post("/settings/evening", url.Values{"at": {"21:00"}, "on": {"1"}}))
	if panel := notificationPanel(t, f); strings.Contains(panel, "turned itself off") || !strings.Contains(panel, "checked") {
		t.Errorf("turned on again:\n%s", panel)
	}
}

type brokenNotification struct{}

func (brokenNotification) Status(context.Context, time.Time) (eveningset.NotificationStatus, error) {
	return eveningset.NotificationStatus{}, errors.New("no table")
}
func (brokenNotification) Save(context.Context, eveningset.TimeOfDay, bool, time.Time) error {
	return errors.New("no table")
}

func TestANotificationSettingThatIsNotSavedIsAnError(t *testing.T) {
	log := evidencetest.Capture(t)
	f := newFixture()
	f.notification = brokenNotification{}
	if w := f.serve(post("/settings/evening", url.Values{"at": {"21:00"}})); w.Code != http.StatusInternalServerError {
		t.Errorf("save = %d", w.Code)
	}
	if r := log.OneError(); r.Code != "pwa.save_failed" || r.Func != "App.saveEveningNotification" {
		t.Errorf("record = %+v", r)
	}
}
