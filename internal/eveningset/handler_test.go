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
	if w := r.post("", "secret", at9(1).Add(-time.Minute)); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"due":false}` {
		t.Fatalf("early = %d %s", w.Code, w.Body)
	}
	if w := r.post("/2026-12-01/sent", "secret", at9(1)); w.Code != http.StatusNotFound {
		t.Errorf("sent before a claim = %d", w.Code)
	}
	w := r.post("", "secret", at9(1))
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("answer = %s, %v", w.Body, err)
	}
	if got["due"] != true || got["evening"] != "2026-12-01" || got["title"] != "Evening Set" || got["link"] != "https://agregado.example/evening" ||
		got["text"] != "1 article is waiting, about 1 minute to read.\nhttps://agregado.example/evening" {
		t.Errorf("answer = %v", got)
	}
	if w := r.post("", "secret", at9(1)); strings.TrimSpace(w.Body.String()) != `{"due":false}` {
		t.Errorf("again = %s", w.Body)
	}
	for range 2 { // n8n may repeat it
		if w := r.post("/2026-12-01/sent", "secret", at9(1)); w.Code != http.StatusNoContent {
			t.Errorf("sent = %d %s", w.Code, w.Body)
		}
	}
	if n, err := r.store.IgnoredInARow(ctx, time.Time{}, day0(2)); err != nil || n != 1 {
		t.Errorf("counted %d, %v", n, err)
	}
	if w := r.post("/tonight/sent", "secret", at9(1)); w.Code != http.StatusBadRequest {
		t.Errorf("a bad date = %d", w.Code)
	}
}

func TestTheAPINeedsTheSecret(t *testing.T) {
	r := newNotifyRig(t, "")
	r.save("a", 1)
	for _, path := range []string{"", "/2026-12-01/sent"} {
		if w := r.post(path, "wrong", at9(1)); w.Code != http.StatusUnauthorized {
			t.Errorf("POST %q = %d", path, w.Code)
		}
	}
	if !r.claim(at9(1)).Due {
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
	down := newNotifyRig(t, "")
	down.karakeep.SetDown(true)
	broken := newNotifyRig(t, "")
	broken.notifier = eveningset.NewNotifier(broken.service, broken.store, brokenSettings{}, "")
	for _, c := range []struct {
		name string
		r    *notifyRig
		want int
	}{{"Karakeep down", down, http.StatusServiceUnavailable}, {"the database down", broken, http.StatusInternalServerError}} {
		log := evidencetest.Capture(t)
		w := c.r.post("", "secret", at9(1))
		if w.Code != c.want || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "127.0.0.1") {
			t.Errorf("%s = %d %s", c.name, w.Code, w.Body)
		}
		if rec := log.OneError(); rec.Code != "evening.notification_failed" || rec.Func != "Handler.Claim" {
			t.Errorf("%s: record = %+v", c.name, rec)
		}
	}
}
