package eveningset_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

func (r *notifyRig) post(path, secret string, now time.Time) *httptest.ResponseRecorder {
	h := eveningset.NewHandler("secret", r.notifier, func() time.Time { return now })
	router := chi.NewRouter()
	router.Post("/api/private/evening/notification", h.Claim)
	router.Post("/api/private/evening/notification/{evening}/sent", h.Sent)
	req := httptest.NewRequest(http.MethodPost, "/api/private/evening/notification"+path, nil)
	req.Header.Set("X-Enrichment-Secret", secret)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestTheAPIAnswersYesOnceAndHearsThatItWasSent(t *testing.T) {
	r := newNotifyRig(t, "https://agregado.example")
	r.save("a", 1)
	if w := r.post("", "secret", morning(1).Add(-time.Minute)); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"due":false}` {
		t.Fatalf("early = %d %s", w.Code, w.Body)
	}
	if w := r.post("/2026-12-01/sent", "secret", morning(1)); w.Code != http.StatusNotFound {
		t.Errorf("sent before a claim = %d", w.Code)
	}
	w := r.post("", "secret", morning(1))
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("answer = %s, %v", w.Body, err)
	}
	if got["due"] != true || got["evening"] != "2026-12-01" || got["title"] != "To Read" || got["link"] != "https://agregado.example/evening" ||
		got["text"] != "1 thing to read is waiting, about 1 minute.\nhttps://agregado.example/evening" {
		t.Errorf("answer = %v", got)
	}
	if w := r.post("", "secret", morning(1)); strings.TrimSpace(w.Body.String()) != `{"due":false}` {
		t.Errorf("again = %s", w.Body)
	}
	for range 2 { // n8n may repeat it
		if w := r.post("/2026-12-01/sent", "secret", morning(1)); w.Code != http.StatusNoContent {
			t.Errorf("sent = %d %s", w.Code, w.Body)
		}
	}
	if n, err := r.store.IgnoredInARow(ctx, time.Time{}, day0(2)); err != nil || n != 1 {
		t.Errorf("counted %d, %v", n, err)
	}
	if w := r.post("/tonight/sent", "secret", morning(1)); w.Code != http.StatusBadRequest {
		t.Errorf("a bad date = %d", w.Code)
	}
}

func TestTheAPINeedsTheSecret(t *testing.T) {
	r := newNotifyRig(t, "")
	r.save("a", 1)
	for _, path := range []string{"", "/2026-12-01/sent"} {
		if w := r.post(path, "wrong", morning(1)); w.Code != http.StatusUnauthorized {
			t.Errorf("POST %q = %d", path, w.Code)
		}
	}
	if !r.claim(morning(1)).Due {
		t.Error("a refused call used the evening's notification up")
	}
	w := httptest.NewRecorder()
	eveningset.NewHandler("", r.notifier, nil).Claim(w, httptest.NewRequest(http.MethodPost, "/", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("without a secret configured = %d", w.Code)
	}
}

type brokenSettings struct {
	eveningset.NotificationSettingsStore
}

func (brokenSettings) EveningNotification(context.Context) (eveningset.NotificationSettings, error) {
	return eveningset.NotificationSettings{}, errors.New("private detail")
}

func TestAFailureIsAnErrorAndNamesNothingPrivate(t *testing.T) {
	broken := newNotifyRig(t, "")
	broken.notifier = eveningset.NewNotifier(broken.service, broken.store, brokenSettings{}, "")
	log := evidencetest.Capture(t)
	w := broken.post("", "secret", morning(1))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "private") {
		t.Errorf("the database down = %d %s", w.Code, w.Body)
	}
	if rec := log.OneError(); rec.Code != "evening.notification_failed" || rec.Func != "Handler.Claim" {
		t.Errorf("record = %+v", rec)
	}
}

func TestKarakeepBeingDownIsAnAnswerAndNoFailure(t *testing.T) {
	r := newNotifyRig(t, "")
	r.karakeep.SetDown(true)
	log := evidencetest.Capture(t)
	w := r.post("", "secret", morning(1))
	r.service.Wait(ctx)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"due":false,"reason":"the saved links cannot be reached"}` {
		t.Errorf("answer = %d %s", w.Code, w.Body)
	}
	if strings.Contains(log.String(), "127.0.0.1") || strings.Contains(log.String(), "ERROR") || strings.Contains(log.String(), `"evidence"`) {
		t.Errorf("log:\n%s", log)
	}
}

func TestEveryPollMatchesAFewBookmarksWhateverTheHour(t *testing.T) {
	r := newNotifyRig(t, "")
	r.saveSetting(berlin(1, 0), "08:15", false)
	r.goals.set("sailing")
	for _, id := range []string{"a", "b", "c", "d"} {
		r.save(id, 1)
	}
	hold := make(chan struct{})
	r.matcher.before = func(context.Context) { <-hold }
	r.post("", "wrong", berlin(2, 9))
	r.post("", "secret", berlin(2, 9)) // answered though the model is not
	r.post("", "secret", berlin(2, 10))
	close(hold)
	r.service.Wait(ctx)
	if n := len(r.matcher.calls()); n != eveningset.MatchesPerPoll {
		t.Errorf("asked %d times", n)
	}
	r.post("", "secret", berlin(2, 11))
	r.service.Wait(ctx)
	if n := len(r.matcher.calls()); n != 4 {
		t.Errorf("asked %d times in all", n)
	}
}
