package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/felipeafreitas/agregado/internal/domain"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
)

func do(h http.HandlerFunc, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestAVoteThatIsNotStoredIsARecordAndShowsNoErrorText(t *testing.T) {
	log := evidencetest.Capture(t)
	votes := &fakeExplicitVoteRecorder{err: &pgconn.PgError{Code: "42703", Message: `column "vote" does not exist`}}
	w := do(NewExplicitFeedbackHandler(votes, noTitles(), nil).Handle, feedbackRequestWithID("article-1", "up"))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "column") {
		t.Errorf("answer = %d %q", w.Code, w.Body)
	}
	if r := log.OneError(); r.Code != "feedback.vote_failed" || r.Cause != "own" || r.Func != "ExplicitFeedbackHandler.Handle" {
		t.Errorf("record = %+v", r)
	}
}

func TestAVoteOnNoArticleIsNotFound(t *testing.T) {
	log := evidencetest.Capture(t)
	votes := &fakeExplicitVoteRecorder{err: preferenceexport.ErrNotFound}
	if w := do(NewExplicitFeedbackHandler(votes, noTitles(), nil).Handle, feedbackRequestWithID("old", "up")); w.Code != http.StatusNotFound {
		t.Errorf("answer = %d", w.Code)
	}
	if len(log.Records()) != 0 {
		t.Errorf("log:\n%s", log)
	}
}

func TestAnOldLinkThatFailsIsARecordAndAnUnknownOneIsNot(t *testing.T) {
	log := evidencetest.Capture(t)
	if w := do(NewArticleHandler(&fakeArticleRepo{}).Open, requestWithID("missing")); w.Code != http.StatusNotFound || len(log.Records()) != 0 {
		t.Errorf("unknown id: %d, log:\n%s", w.Code, log)
	}
	down := &pgconn.PgError{Code: "57P01"}
	do(NewArticleHandler(&fakeArticleRepo{getByIDErr: down}).Open, requestWithID("a"))
	article := &domain.Article{ID: "a", ExternalURL: strptr("https://example.com/a")}
	do(NewArticleHandler(&fakeArticleRepo{articles: map[string]*domain.Article{"a": article}, markReadErr: errors.New("x")}).Open, requestWithID("a"))
	got := log.Errors()
	if len(got) != 2 || got[0].Code != "database.unavailable" || got[1].Code != "article.open_failed" {
		t.Errorf("records = %+v", got)
	}
}

type deadDatabase struct{}

func (deadDatabase) Ping(context.Context) error {
	return errors.New("dial tcp 10.0.0.5:5432: i/o timeout")
}

func TestTheDatabaseHealthCheckShowsNoErrorText(t *testing.T) {
	log := evidencetest.Capture(t)
	w := do((&Server{db: deadDatabase{}}).dbHealthHandler, httptest.NewRequest(http.MethodGet, "/health/db", nil))
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "10.0.0.5") {
		t.Errorf("answer = %d %q", w.Code, w.Body)
	}
	if r := log.OneError(); r.Code != "database.unavailable" || r.Cause != "dependency" {
		t.Errorf("record = %+v", r)
	}
}

func TestAPanicInARouteIsARecordAndA500(t *testing.T) {
	log := evidencetest.Capture(t)
	s := NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, func(r chi.Router) {
		r.Get("/", func(http.ResponseWriter, *http.Request) { panic("broken") })
	})
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/?q=secret", nil))
	if w.Code != http.StatusInternalServerError {
		t.Errorf("answer = %d", w.Code)
	}
	if r := log.OneError(); r.Code != "app.panic" || r.File != "internal/api/evidence_test.go" {
		t.Errorf("record = %+v", r)
	}
	if strings.Contains(log.String(), "secret") {
		t.Errorf("the query string was logged:\n%s", log)
	}
}

func TestStartReturnsWhenThePortIsTaken(t *testing.T) {
	taken, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	_, port, _ := net.SplitHostPort(taken.Addr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).Start(ctx, port); !errors.Is(err, ErrNotServing) || ctx.Err() != nil {
		t.Errorf("Start = %v", err)
	}
}

func TestStartEndsCleanlyWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	if err := NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).Start(ctx, "0"); err != nil {
		t.Errorf("Start = %v", err)
	}
}
