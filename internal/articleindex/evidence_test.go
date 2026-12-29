package articleindex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
	"github.com/felipeafreitas/agregado/internal/ingestion/fetch"
	"github.com/felipeafreitas/agregado/internal/sources"
)

type failingFetcher struct{ err error }

func (f failingFetcher) Fetch(context.Context, string) (fetch.Result, error) {
	return fetch.Result{}, f.err
}

// brokenStore fails to save the finished Article.
type brokenStore struct {
	fakeStore
	err error
}

func (s *brokenStore) Complete(context.Context, Record) error { return s.err }

const enrichBody = `{"entry_id":7,"canonical_url":"https://example.com/a","title":"A","source_id":"3"}`

func enrich(t *testing.T, s *Service, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/private/articles/enrich", strings.NewReader(body))
	r.Header.Set("X-Enrichment-Secret", "secret")
	w := httptest.NewRecorder()
	NewHandler("secret", s).Handle(w, r)
	return w
}

func TestAFailedEnrichmentIsOneErrorRecord(t *testing.T) {
	good := &fakeModel{summary: "s", tag: "ai", score: 4}
	records := map[string]Record{}
	for name, c := range map[string]struct {
		service     *Service
		code, cause string
	}{
		"site refuses": {NewService(&fakeStore{records: map[string]Record{}}, failingFetcher{fetch.ErrBlocked}, good, fakePreferences{}),
			"article.fetch_failed", "dependency"},
		"no text on the page": {NewService(&fakeStore{records: map[string]Record{}}, failingFetcher{fetch.ErrThinContent}, good, fakePreferences{}),
			"article.fetch_failed", "unknown"},
		"score out of range": {NewService(&fakeStore{records: map[string]Record{}}, &fakeFetcher{text: "body"}, &fakeModel{summary: "s", tag: "ai", score: 9}, fakePreferences{}),
			"ai.unusable_answer", "unknown"},
		"broken query": {NewService(&brokenStore{fakeStore{records: records}, &pgconn.PgError{Code: "42703"}}, &fakeFetcher{text: "body"}, good, fakePreferences{}),
			"article.enrich_failed", "own"},
	} {
		t.Run(name, func(t *testing.T) {
			log := evidencetest.Capture(t)
			w := enrich(t, c.service, enrichBody)
			if w.Code != http.StatusInternalServerError || w.Body.String() != "enrichment failed\n" {
				t.Errorf("answer = %d %q", w.Code, w.Body)
			}
			r := log.OneError()
			if r.Code != c.code || r.Cause != c.cause || r.Op != "article.enrich" {
				t.Errorf("record = %+v; want %s, %s", r, c.code, c.cause)
			}
			if r.File != "internal/articleindex/handler.go" || r.Func != "Handler.Handle" {
				t.Errorf("place = %s %s", r.File, r.Func)
			}
			if len(log.Heartbeats()) != 0 {
				t.Error("a failed run wrote a heartbeat")
			}
		})
	}
}

func TestARefusedRequestIsNoError(t *testing.T) {
	log := evidencetest.Capture(t)
	w := enrich(t, NewService(&fakeStore{records: map[string]Record{}}, &fakeFetcher{}, &fakeModel{}, fakePreferences{}), `{"entry_id":7,"canonical_url":"nope","title":"A"}`)
	if w.Code != http.StatusBadRequest || len(log.Records()) != 0 {
		t.Errorf("answer = %d %q, log:\n%s", w.Code, w.Body, log)
	}
}

func TestEachEnrichedArticleIsOneHeartbeat(t *testing.T) {
	log := evidencetest.Capture(t)
	s := NewService(&fakeStore{records: map[string]Record{}}, &fakeFetcher{text: "body"}, &fakeModel{summary: "s", tag: "ai", score: 4}, fakePreferences{})
	if w := enrich(t, s, enrichBody); w.Code != http.StatusCreated {
		t.Fatalf("answer = %d", w.Code)
	}
	if w := enrich(t, s, enrichBody); w.Code != http.StatusOK { // n8n's retry
		t.Fatalf("answer = %d", w.Code)
	}
	if beats := log.Heartbeats(); len(beats) != 1 || beats[0].Op != "article.enrich" || beats[0].Line["article_id"] != "index-1" {
		t.Errorf("heartbeats = %+v", beats)
	}
}

func TestAnIssueWithoutItemsIsAnUnusableAnswer(t *testing.T) {
	log := evidencetest.Capture(t)
	run := newRoundupRun(sources.Roundup)
	enrich(t, run.svc, `{"entry_id":7,"canonical_url":"https://example.com/a","title":"A","source_id":"`+issueRequest().SourceID+`","bridge_content":"<p>x</p>"}`)
	if r := log.OneError(); r.Code != "ai.unusable_answer" {
		t.Errorf("record = %+v", r)
	}
}

func TestAnAbandonedEnrichmentIsNoError(t *testing.T) {
	log := evidencetest.Capture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(enrichBody)).WithContext(ctx)
	r.Header.Set("X-Enrichment-Secret", "secret")
	NewHandler("secret", NewService(&fakeStore{records: map[string]Record{}}, failingFetcher{errors.Join(errors.New("get"), context.Canceled)}, &fakeModel{}, fakePreferences{})).
		Handle(httptest.NewRecorder(), r)
	if len(log.Records()) != 0 {
		t.Errorf("log:\n%s", log)
	}
}
