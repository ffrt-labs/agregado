package digestartifact

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

type failingFrontier struct{ err error }

func (f failingFrontier) Select(context.Context, []Candidate) ([]Choice, error) { return nil, f.err }

func buildDigest(s *Service) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/private/digests/2026-12-18", nil)
	r.Header.Set("X-Enrichment-Secret", "secret")
	w := httptest.NewRecorder()
	NewHandler("secret", s).Handle(w, r)
	return w
}

func oneArticle() *memoryStore {
	return &memoryStore{artifacts: map[string]Artifact{}, articles: []Article{{ID: "a", CanonicalURL: "https://a.example", Title: "A", Score: 5}}}
}

func TestADigestThatFailsIsOneErrorRecord(t *testing.T) {
	log := evidencetest.Capture(t)
	quota := evidence.Mark(errors.New("out of neurons"), evidence.ModelRateLimited, evidence.Dependency)
	w := buildDigest(NewService(oneArticle(), failingFrontier{quota}, "", 3, 10))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "neurons") {
		t.Errorf("answer = %d %q", w.Code, w.Body)
	}
	r := log.OneError()
	if r.Code != "ai.rate_limited" || r.Cause != "dependency" || r.Op != "digest.build" ||
		r.File != "internal/digestartifact/handler.go" || r.Func != "Handler.Handle" {
		t.Errorf("record = %+v", r)
	}
	if !strings.Contains(r.Err, "frontier select, after") || !strings.Contains(r.Err, "out of neurons") {
		t.Errorf("err = %q", r.Err)
	}
	if len(log.Heartbeats()) != 0 {
		t.Error("a failed Digest wrote a heartbeat")
	}
}

func TestABuiltDigestIsAHeartbeatAndAnEmptyOneIsNot(t *testing.T) {
	log := evidencetest.Capture(t)
	buildDigest(NewService(oneArticle(), &fakeFrontier{chooseNone: true}, "", 3, 10))
	if len(log.Records()) != 0 {
		t.Errorf("an empty Digest left a record:\n%s", log)
	}
	s := NewService(oneArticle(), &fakeFrontier{}, "", 3, 10)
	for range 2 { // the second time it is served as saved
		buildDigest(s)
	}
	if beats := log.Heartbeats(); len(beats) != 2 || beats[0].Op != "digest.build" || beats[0].Line["selected"] != float64(1) {
		t.Errorf("heartbeats = %+v", beats)
	}
}

func TestADigestWithoutItsWeekendBlockIsAnErrorAndAHeartbeat(t *testing.T) {
	log := evidencetest.Capture(t)
	s := weekendService(&memoryStore{artifacts: map[string]Artifact{}, articles: scoreArticles()},
		&fakeListings{day: time.Friday, err: &pgconn.PgError{Code: "42P01"}})
	if w := buildDigest(s); w.Code != http.StatusCreated {
		t.Fatalf("answer = %d", w.Code)
	}
	r := log.OneError()
	if r.Code != "digest.weekend_failed" || r.Cause != "own" || r.Op != "digest.build" ||
		r.File != "internal/digestartifact/weekend.go" || r.Func != "Service.weekend" {
		t.Errorf("record = %+v", r)
	}
	if len(log.Heartbeats()) != 1 {
		t.Error("the Digest was built and wrote no heartbeat")
	}
}
