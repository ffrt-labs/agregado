package preferences

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

// brokenStore is the database down, for every call.
type brokenStore struct{ fakeStore }

var databaseDown = &pgconn.PgError{Code: "57P01", Message: "terminating connection"}

func (*brokenStore) Current(context.Context) (string, error)            { return "", databaseDown }
func (*brokenStore) Save(context.Context, string, string) (bool, error) { return false, databaseDown }

func call(handle http.HandlerFunc, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.Header.Set("X-Enrichment-Secret", "secret")
	w := httptest.NewRecorder()
	handle(w, r)
	return w
}

func TestEachFailedCallIsOneErrorRecord(t *testing.T) {
	h := NewHandler("secret", NewService(&brokenStore{}, fakeSignals{}, nil))
	for _, c := range []struct {
		handle   http.HandlerFunc
		status   int
		function string
		op       string
	}{
		{h.Get, http.StatusInternalServerError, "Handler.Get", ""},
		{h.Put, http.StatusInternalServerError, "Handler.Put", ""},
		{h.Regenerate, http.StatusBadGateway, "Handler.Regenerate", "preferences.regenerate"},
	} {
		t.Run(c.function, func(t *testing.T) {
			log := evidencetest.Capture(t)
			w := call(c.handle, seed)
			if w.Code != c.status || strings.Contains(w.Body.String(), "terminating") {
				t.Errorf("answer = %d %q", w.Code, w.Body)
			}
			if r := log.OneError(); r.Code != "database.unavailable" || r.Cause != "dependency" || r.Func != c.function || r.Op != c.op {
				t.Errorf("record = %+v", r)
			}
		})
	}
}

func TestARejectedRewriteIsTheModelsAnswerAndNotShown(t *testing.T) {
	log := evidencetest.Capture(t)
	store := &fakeStore{versions: []string{Normalize(seed)}}
	w := call(NewHandler("secret", NewService(store, fakeSignals{{Title: "x", Vote: "up"}}, &fakeRewriter{output: "Sure!"})).Regenerate, "")
	if w.Code != http.StatusBadGateway || w.Body.String() != "regeneration failed\n" {
		t.Errorf("answer = %d %q", w.Code, w.Body)
	}
	if r := log.OneError(); r.Code != "ai.unusable_answer" || r.Cause != "unknown" || len(log.Heartbeats()) != 0 {
		t.Errorf("record = %+v", r)
	}
}

func TestANightlyRunIsAHeartbeatEvenWithNothingToDo(t *testing.T) {
	log := evidencetest.Capture(t)
	h := NewHandler("secret", NewService(&fakeStore{versions: []string{Normalize(seed)}}, fakeSignals{}, nil))
	if w := call(h.Regenerate, ""); w.Code != http.StatusOK {
		t.Fatalf("answer = %d", w.Code)
	}
	if beats := log.Heartbeats(); len(beats) != 1 || beats[0].Op != "preferences.regenerate" {
		t.Errorf("heartbeats = %+v", beats)
	}
	// Before any profile there is nothing to rewrite: neither done nor broken.
	call(NewHandler("secret", NewService(&fakeStore{}, fakeSignals{}, nil)).Regenerate, "")
	if n := len(log.Records()); n != 1 {
		t.Errorf("%d records, want the first run's alone", n)
	}
}
